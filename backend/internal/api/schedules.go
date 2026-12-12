package api

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

type scheduleSummary struct {
	DatasetVersionID int64     `json:"dataset_version_id,omitempty"`
	Archived         bool      `json:"archived"`
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	CreatedAt        time.Time `json:"created_at"`
}

type scheduleDetail struct {
	DatasetVersionID int64                      `json:"dataset_version_id,omitempty"`
	Archived         bool                       `json:"archived"`
	TeachingWeeks    []int                      `json:"teaching_weeks,omitempty"`
	Ready            bool                       `json:"ready"`
	MissingHours     int                        `json:"missing_hours"`
	Violations       []edit.Violation           `json:"violations,omitempty"`
	ID               int64                      `json:"id"`
	Name             string                     `json:"name"`
	CreatedAt        time.Time                  `json:"created_at"`
	Days             int                        `json:"days"`
	PeriodsPerDay    int                        `json:"periods_per_day"`
	Periods          []period                   `json:"periods"`
	Lessons          []generation.PreviewLesson `json:"lessons"`
	Placed           int                        `json:"placed"`
	HardViolations   int                        `json:"hard_violations"`
	SoftPenalty      float64                    `json:"soft_penalty"`
	// WeightsSnapshot is the effective soft-criterion weights used to generate this schedule.
	WeightsSnapshot map[string]float64 `json:"weights_snapshot,omitempty"`
	WeightProfileID *int64             `json:"weight_profile_id,omitempty"`
	// Soft lists every soft criterion with its value, effective weight and weighted contribution.
	Soft []generation.SoftCriterion `json:"soft,omitempty"`
}

func (s *server) listSchedules(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		rows, err := q.ListSchedules(ctx)
		if err != nil {
			return nil, err
		}
		return mapSlice(rows, func(x db.Schedule) scheduleSummary {
			return scheduleSummary{DatasetVersionID: x.DatasetVersionID.Int64, Archived: x.Archived, ID: x.ID, Name: x.Name, CreatedAt: x.CreatedAt.Time}
		}), nil
	})
}

func (s *server) getSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		row, sch, periodRows, err := s.store.ReadSchedule(ctx, id)
		if err != nil {
			return nil, orNotFound(err, "schedule")
		}
		p := sch.P
		grid := p.Grid
		assignments := sch.Assignments()
		lessons := make([]generation.PreviewLesson, 0, len(p.Lessons))
		placed := 0
		for i := range p.Lessons {
			if sch.Semester != nil && sch.Semester.Plans[i].Duration == 0 {
				continue
			}
			a := assignments[i]
			if a.Placed {
				placed++
			}
			lessons = append(lessons, generation.DescribeScheduleLesson(sch, int32(i)))
		}
		hardViolations, _ := hard.Split(hard.Check(sch, nil))
		weights := weightsForSchedule(row)
		var weightProfileID *int64
		if row.WeightProfileID.Valid {
			id := row.WeightProfileID.Int64
			weightProfileID = &id
		}
		var teachingWeeks []int
		var missingHours int
		hardCount := len(hardViolations)
		if sch.Semester != nil {
			teachingWeeks = sch.Semester.Config.Weeks
			hardCount = hard.ConflictCount(hardViolations)
			missingHours, _ = hard.MissingSemesterHours(sch)
		}
		return scheduleDetail{DatasetVersionID: row.DatasetVersionID.Int64, Archived: row.Archived,
			TeachingWeeks: teachingWeeks, Ready: placed == len(lessons) && len(hardViolations) == 0,
			MissingHours: missingHours, Violations: edit.ConvertViolations(p, hardViolations),
			ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt.Time,
			Days: int(grid.Days), PeriodsPerDay: int(grid.PeriodsPerDay),
			Periods: mapSlice(periodRows, toPeriod), Lessons: lessons, Placed: placed,
			HardViolations:  hardCount,
			SoftPenalty:     soft.New(p).Full(sch).Total(weights),
			WeightsSnapshot: weightsSnapshot(weights),
			WeightProfileID: weightProfileID,
			Soft:            generation.SoftCriterias(p, sch, weights),
		}, nil
	})
}

func weightsForSchedule(row db.Schedule) soft.Weights {
	w := soft.DefaultWeights()
	if len(row.WeightsSnapshot) == 0 {
		return w
	}
	var m map[string]float64
	if json.Unmarshal(row.WeightsSnapshot, &m) != nil {
		return w
	}
	for k, v := range m {
		if c, ok := soft.ParseCriterion(k); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			w[c] = v
		}
	}
	return w
}

func weightsSnapshot(w soft.Weights) map[string]float64 {
	out := make(map[string]float64, soft.NumCriteria)
	for c := soft.Criterion(0); c < soft.NumCriteria; c++ {
		out[c.Key()] = w[c]
	}
	return out
}
