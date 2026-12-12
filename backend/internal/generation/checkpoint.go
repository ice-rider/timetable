package generation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/stageb"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

const searchVersion = 1

var ErrIncompatibleSearch = errors.New("search input or algorithm changed; start a new branch")

// SearchState is private to a running job. It never creates a user schedule.
type SearchState struct {
	Version  int
	Input    [32]byte
	Seed     uint64
	Elapsed  time.Duration
	Workers  []stageb.State
	Semester *SemesterState
	Actor    store.Actor
}

// Semester attempts restart at a batch boundary with disjoint PCG seeds.
type SemesterState struct {
	Best        []engine.Assignment
	NextSeed    uint64
	Steps       int64
	Parallelism int
}

func inputDigest(p *engine.Problem, cfg *engine.SemesterConfig, opt Options) ([32]byte, error) {
	divisions := make([]string, p.Divisions)
	for i := range divisions {
		divisions[i] = p.DivisionName(int32(i))
	}
	raw, err := json.Marshal([]any{p, divisions, cfg, opt.Weights, opt.UntilStopped})
	return sha256.Sum256(raw), err
}

func (s *Service) ReadSearch(ctx context.Context, id string) (*SearchState, error) {
	row, err := s.st.ReadSearchCheckpoints(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, raw := range [][]byte{row.Latest, row.Previous} {
		if len(raw) <= sha256.Size {
			continue
		}
		payload := raw[sha256.Size:]
		digest := sha256.Sum256(payload)
		if !bytes.Equal(digest[:], raw[:sha256.Size]) {
			continue
		}
		var state SearchState
		if json.Unmarshal(payload, &state) != nil {
			continue
		}
		if state.Version != searchVersion {
			return nil, ErrIncompatibleSearch
		}
		return &state, nil
	}
	return nil, errors.New("no intact search checkpoint")
}

func (s *Service) writeSearch(ctx context.Context, id string, state SearchState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	return s.st.RotateSearchCheckpoint(ctx, db.RotateSearchCheckpointParams{JobID: id, Latest: append(digest[:], payload...)})
}

type searchRecorder struct {
	mu    sync.Mutex
	state SearchState
	start time.Time
	prior time.Duration
	last  time.Time
	write func(SearchState) error
}

func (s *Service) prepareSearch(ctx context.Context, actor store.Actor, p *engine.Problem, cfg *engine.SemesterConfig, opt *Options) error {
	if opt.JobID == "" {
		return nil
	}
	hash, err := inputDigest(p, cfg, *opt)
	if err != nil {
		return fmt.Errorf("fingerprint search: %w", err)
	}
	state := SearchState{Version: searchVersion, Input: hash, Seed: opt.Seed, Actor: actor}
	if saved := opt.Restore; saved != nil {
		if saved.Version != searchVersion || saved.Input != hash || saved.Seed != opt.Seed || (saved.Semester != nil) != (cfg != nil) {
			return ErrIncompatibleSearch
		}
		state = *saved
		if cfg != nil {
			if len(saved.Semester.Best) != len(p.Lessons) {
				return ErrIncompatibleSearch
			}
			opt.Parallelism = saved.Semester.Parallelism
		} else {
			if len(saved.Workers) == 0 {
				return ErrIncompatibleSearch
			}
			for _, w := range saved.Workers {
				if len(w.Current) != len(p.Lessons) || w.Best == nil || len(w.Best.Assignments) != len(p.Lessons) {
					return ErrIncompatibleSearch
				}
			}
			opt.Parallelism = len(saved.Workers)
		}
	}
	if cfg == nil {
		state.Workers = make([]stageb.State, resolveParallelism(opt.Parallelism))
	}
	opt.recorder = &searchRecorder{state: state, start: time.Now(), prior: state.Elapsed, write: func(st SearchState) error {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return s.writeSearch(saveCtx, opt.JobID, st)
	}}
	return nil
}

func (r *searchRecorder) worker(i int, state stageb.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Workers[i] = state
	for _, w := range r.state.Workers {
		if w.Best == nil {
			return
		}
	}
	r.flush()
}

func (r *searchRecorder) semester(best semesterBest, next uint64, steps int64, workers int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if best.zero() {
		r.last = time.Time{}
	}
	if time.Since(r.last) < time.Minute {
		return
	}
	r.state.Semester = &SemesterState{Best: best.s.Assignments(), NextSeed: next, Steps: steps, Parallelism: workers}
	r.flush()
}

func (r *searchRecorder) flush() {
	if time.Since(r.last) < time.Minute {
		return
	}
	r.state.Elapsed = r.prior + time.Since(r.start)
	if err := r.write(r.state); err != nil {
		slog.Error("cannot persist generation checkpoint", "error", err)
		return
	}
	r.last = time.Now()
	// Require a fresh snapshot from every worker before the next rotation.
	clear(r.state.Workers)
}
