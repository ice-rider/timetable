// Command day-gate evaluates a local ordered queue of completed atomic
// candidates. It does not change the standard scheduling or editing paths.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/move"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
)

type placement struct {
	LessonID        domain.LessonID `json:"lesson_id"`
	RoomID          domain.RoomID   `json:"room_id"` // zero for roomless teaching
	Slot            domain.Slot     `json:"slot"`
	Weeks           uint64          `json:"weeks"` // one-based weeks encoded as bit (week-1)
	Duration        uint8           `json:"duration"`
	Pinned          bool            `json:"pinned,omitempty"`
	AlternatingWith domain.LessonID `json:"alternating_with,omitempty"`
}

type request struct {
	Problem    engine.Input          `json:"problem"`
	Semester   engine.SemesterConfig `json:"semester"`
	Draft      []placement           `json:"draft"`
	Protected  []domain.LessonID     `json:"protected,omitempty"`
	Candidates [][]placement         `json:"candidates"`
}

type report struct {
	Early               bool    `json:"early_day_limit"`
	Attempted           int     `json:"attempted"`
	NativeChecks        int     `json:"native_checks"`
	EarlyDailyRejects   int     `json:"early_daily_rejections"`
	NativeDailyRejects  int     `json:"native_daily_rejections"`
	Fallbacks           int     `json:"gate_fallbacks"`
	OtherRejects        int     `json:"other_rejections"`
	Chosen              int     `json:"chosen_candidate,omitempty"` // one-based index, not a lesson ID
	InitialMissingHours int     `json:"initial_missing_hours"`
	FinalMissingHours   int     `json:"final_missing_hours"`
	FinalSoftPenalty    float64 `json:"final_soft_penalty"`
}

func main() { os.Exit(commandExitCode()) }

func commandExitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Stdin, os.Stdout, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func run(ctx context.Context, input io.Reader, output io.Writer, args []string) error {
	f := flag.NewFlagSet("day-gate", flag.ContinueOnError)
	early := f.Bool("early-day-limit", false, "enable exact early filtering on final complete atomic candidates")
	demo := f.Bool("demo", false, "use a small built-in synthetic scheduling queue")
	budget := f.Int("exact-budget", 12, "maximum full authoritative candidate checks")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *budget < 1 || *budget > 2048 {
		return errors.New("expected no positional args and an exact budget of 1..2048")
	}
	var q request
	if *demo {
		q = demoRequest()
	} else {
		const inputLimit = 16 << 20
		d := json.NewDecoder(io.LimitReader(input, inputLimit))
		d.DisallowUnknownFields()
		if err := d.Decode(&q); err != nil {
			return errors.New("invalid local candidate JSON")
		}
		var rest any
		if err := d.Decode(&rest); !errors.Is(err, io.EOF) {
			return errors.New("expected a single JSON request")
		}
	}
	out, err := evaluate(ctx, q, *early, *budget)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(out)
}

func evaluate(ctx context.Context, q request, early bool, budget int) (report, error) {
	out := report{Early: early}
	if len(q.Candidates) == 0 || len(q.Candidates) > 2048 {
		return out, errors.New("expected 1..2048 candidates")
	}
	if len(q.Semester.Weeks) == 0 || len(q.Semester.PartTime) > 0 {
		return out, errors.New("requires exact teaching weeks; this standalone input does not include computed part-time day exceptions")
	}
	p, err := engine.NewProblem(q.Problem)
	if err != nil {
		return out, errors.New("invalid problem")
	}
	cp, err := compiler.Compile(ctx, p, q.Semester)
	if err != nil {
		return out, errors.New("cannot compile supplied exact semester")
	}
	s := engine.NewSchedule(p)
	s.Semester = cp.Semester
	translate := func(x placement) (move.Change, error) {
		l, ok := p.LessonIndex(x.LessonID)
		if !ok {
			return move.Change{}, errors.New("unknown lesson")
		}
		room := engine.None
		if x.RoomID != 0 {
			room, ok = p.RoomIndex(x.RoomID)
			if !ok {
				return move.Change{}, errors.New("unknown room")
			}
		}
		return move.Change{Lesson: l, To: engine.Assignment{Placed: true, Slot: x.Slot, Room: room, Duration: x.Duration,
			Weeks: x.Weeks, Pinned: x.Pinned, AlternatingWith: x.AlternatingWith}}, nil
	}
	drafted := map[int32]bool{}
	for _, x := range q.Draft {
		c, e := translate(x)
		if e != nil || drafted[c.Lesson] {
			return out, errors.New("invalid or repeated frozen assignment")
		}
		if e = s.Set(c.Lesson, c.To); e != nil {
			return out, errors.New("invalid frozen placement")
		}
		drafted[c.Lesson] = true
	}
	if hard.ConflictCount(hard.Check(s, nil)) != 0 {
		return out, errors.New("frozen input has a hard conflict")
	}
	protect := map[int32]bool{}
	for _, id := range q.Protected {
		l, ok := p.LessonIndex(id)
		if !ok || !s.Assignment(l).Placed {
			return out, errors.New("invalid protected assignment")
		}
		protect[l] = true
	}
	before, surplus, _ := hard.SemesterWorkloadCoverage(s)
	out.InitialMissingHours, out.FinalMissingHours = before, before
	scorer := soft.New(p)
	weights := soft.DefaultWeights()
	out.FinalSoftPenalty = scorer.Full(s).Total(weights)
	var idx *hard.StudentDayGate
	if early {
		idx = hard.NewStudentDayGate(s)
	}
	for i, batch := range q.Candidates {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if out.NativeChecks >= budget {
			break
		}
		out.Attempted++
		if len(batch) == 0 || len(batch) > 3 {
			out.OtherRejects++
			continue
		}
		m := move.Move{}
		var day []hard.StudentDayChange
		seen := map[int32]bool{}
		good := true
		for _, x := range batch {
			c, e := translate(x)
			if e != nil || seen[c.Lesson] {
				good = false
				break
			}
			old := s.Assignment(c.Lesson)
			fixed := s.Semester.Plans[c.Lesson].Fixed
			if old.Pinned != c.To.Pinned || (old.Pinned || protect[c.Lesson]) && old != c.To ||
				fixed != nil && c.To != *fixed {
				good = false
				break
			}
			seen[c.Lesson] = true
			m.Changes = append(m.Changes, c)
			day = append(day, hard.StudentDayChange{Lesson: c.Lesson, To: c.To})
		}
		if !good || move.Validate(s, m) != nil {
			out.OtherRejects++
			continue
		}
		if early {
			reject, known := idx.Check(day)
			if !known {
				out.Fallbacks++
			}
			if known && reject {
				out.EarlyDailyRejects++
				continue
			}
		}
		out.NativeChecks++
		next := s.Clone()
		if _, e := move.Apply(next, m); e != nil {
			return out, e
		}
		vs := hard.Check(next, nil) // authoritative and global for every survivor
		if hard.ConflictCount(vs) != 0 {
			daily := false
			for _, v := range vs {
				if v.Rule == hard.StudentDailyLimit && v.Strictness == hard.Hard {
					daily = true
					break
				}
			}
			if daily {
				out.NativeDailyRejects++
			} else {
				out.OtherRejects++
			}
			continue
		}
		missing, extra, _ := hard.SemesterWorkloadCoverage(next)
		if missing > before || extra > surplus {
			out.OtherRejects++
			continue
		}
		penalty := scorer.Full(next).Total(weights)
		if missing < out.FinalMissingHours || missing == out.FinalMissingHours && penalty < out.FinalSoftPenalty {
			out.Chosen, out.FinalMissingHours, out.FinalSoftPenalty = i+1, missing, penalty
		}
	}
	return out, ctx.Err()
}
