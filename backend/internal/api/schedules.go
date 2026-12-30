package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

type scheduleSummary struct {
	DatasetVersionID int64     `json:"dataset_version_id,omitempty"`
	Archived         bool      `json:"archived"`
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	CreatedAt        time.Time `json:"created_at"`
}

type scheduleDetail struct {
	MissingDiagnostics    *hard.MissingDiagnostic    `json:"missing_diagnostics,omitempty"`
	DatasetVersionID      int64                      `json:"dataset_version_id,omitempty"`
	Archived              bool                       `json:"archived"`
	TeachingWeeks         []int                      `json:"teaching_weeks,omitempty"`
	Ready                 bool                       `json:"ready"`
	CalendarsConfirmed    bool                       `json:"calendars_confirmed"`
	SurplusHours          int                        `json:"surplus_hours,omitempty"`
	CourseTerms           []engine.CourseTermSummary `json:"course_terms,omitempty"`
	ExternalFacts         []scheduleExternalFact     `json:"external_facts,omitempty"`
	MissingHours          int                        `json:"missing_hours"`
	Warnings              []string                   `json:"warnings,omitempty"`
	Layer                 engine.StudyFormLayer      `json:"layer,omitempty"`
	IncludedForms         []string                   `json:"included_forms,omitempty"`
	RemainingLessonIDs    []int64                    `json:"remaining_lesson_ids,omitempty"`
	LayerComplete         *bool                      `json:"layer_complete,omitempty"`
	ChangesFromPrevious   *generationLayerDifference `json:"changes_from_previous,omitempty"`
	ChangesFromFirstLayer *generationLayerDifference `json:"changes_from_first_layer,omitempty"`
	Violations            []edit.Violation           `json:"violations,omitempty"`
	ID                    int64                      `json:"id"`
	Name                  string                     `json:"name"`
	CreatedAt             time.Time                  `json:"created_at"`
	Days                  int                        `json:"days"`
	PeriodsPerDay         int                        `json:"periods_per_day"`
	Periods               []period                   `json:"periods"`
	Lessons               []generation.PreviewLesson `json:"lessons"`
	Placed                int                        `json:"placed"`
	HardViolations        int                        `json:"hard_violations"`
	SoftPenalty           float64                    `json:"soft_penalty"`
	// WeightsSnapshot is the effective soft-criterion weights used to generate this schedule.
	WeightsSnapshot map[string]float64 `json:"weights_snapshot,omitempty"`
	WeightProfileID *int64             `json:"weight_profile_id,omitempty"`
	// Soft lists every soft criterion with its value, effective weight and weighted contribution.
	Soft []generation.SoftCriterion `json:"soft,omitempty"`
}

type generationLayerDifference struct {
	ChangedLessons int     `json:"changed_lessons"`
	ChangedWeeks   int     `json:"changed_weeks"`
	RoomChanges    int     `json:"room_changes"`
	TimeChanges    int     `json:"time_changes"`
	Cost           float64 `json:"cost"`
	WeekBasis      string  `json:"week_basis"`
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
	s.read(w, r, func(ctx context.Context, _ *db.Queries) (any, error) {
		row, sch, periodRows, err := s.store.ReadSchedule(ctx, id)
		if err != nil {
			return nil, orNotFound(err, "schedule")
		}
		var teachingWeeks []int
		var missingHours int
		var warnings []string
		var layer engine.StudyFormLayer
		var includedForms []string
		var remainingLessonIDs []int64
		var layerComplete *bool
		var layerRaw string
		var remainingRaw, layerWarningsRaw []byte
		var complete bool
		var changesFromPrevious, changesFromFirstLayer *generationLayerDifference
		layerErr := s.store.Pool().QueryRow(ctx, `SELECT layer,remaining_lesson_ids,warnings,complete FROM planning_versions WHERE schedule_id=$1 AND layer IS NOT NULL ORDER BY id DESC LIMIT 1`, id).Scan(&layerRaw, &remainingRaw, &layerWarningsRaw, &complete)
		switch {
		case layerErr == nil:
			layer = engine.StudyFormLayer(layerRaw)
			includedForms, _ = layer.Forms()
			_ = json.Unmarshal(remainingRaw, &remainingLessonIDs)
			_ = json.Unmarshal(layerWarningsRaw, &warnings)
			layerComplete = &complete
		case !errors.Is(layerErr, pgx.ErrNoRows):
			return nil, layerErr
		default:
			var resultRaw []byte
			jobErr := s.store.Pool().QueryRow(ctx, `SELECT layer,result FROM schedule_jobs WHERE schedule_id=$1 AND layer IS NOT NULL ORDER BY updated_at DESC LIMIT 1`, id).Scan(&layerRaw, &resultRaw)
			if jobErr == nil {
				layer = engine.StudyFormLayer(layerRaw)
				includedForms, _ = layer.Forms()
				var result generation.Result
				if err := json.Unmarshal(resultRaw, &result); err == nil {
					remainingLessonIDs, warnings = result.RemainingLessonIDs, result.Warnings
					complete = result.Ready && len(result.RemainingLessonIDs) == 0 && result.HardViolations == 0
					layerComplete = &complete
				}
			} else if !errors.Is(jobErr, pgx.ErrNoRows) {
				return nil, jobErr
			}
		}
		var resultRaw []byte
		observedDiagnostics := false
		if err := s.store.Pool().QueryRow(ctx, `SELECT result FROM schedule_jobs WHERE schedule_id=$1 AND layer IS NOT NULL ORDER BY updated_at DESC LIMIT 1`, id).Scan(&resultRaw); err == nil {
			var result generation.Result
			if json.Unmarshal(resultRaw, &result) == nil {
				observedDiagnostics = true
				if result.Layer != "" {
					previous := generationLayerDifference(result.ChangesFromPrevious)
					changesFromPrevious = &previous
					if result.ChangesFromFirstLayer.WeekBasis != "" {
						first := generationLayerDifference(result.ChangesFromFirstLayer)
						changesFromFirstLayer = &first
					}
				}
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if len(includedForms) > 0 {
			sch, err = engine.FilterScheduleStudyForms(sch, includedForms...)
			if err != nil {
				return nil, err
			}
		}
		p := sch.P
		grid := p.Grid
		assignments := sch.Assignments()
		lessons := make([]generation.PreviewLesson, 0, len(p.Lessons))
		placed := 0
		for i := range p.Lessons {
			if sch.Semester != nil && sch.Semester.Plans[i].Duration == 0 || sch.Semester == nil && p.Lessons[i].DraftReserve {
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
		var surplusHours int
		var courseTerms []engine.CourseTermSummary
		calendarsConfirmed := true
		hardCount := len(hardViolations)
		if sch.Semester != nil {
			calendarsConfirmed = sch.Semester.CalendarsConfirmed(p)
			teachingWeeks = sch.Semester.Config.Weeks
			hardCount = hard.ConflictCount(hardViolations)
			missingHours, surplusHours, _ = hard.SemesterWorkloadCoverage(sch)
			courseTerms = sch.Semester.CourseTerms
			warnings = distinctScheduleWarnings(p.Groups, warnings, sch.Semester.Warnings)
		}
		if sch.Semester == nil {
			warnings = distinctScheduleWarnings(p.Groups, warnings)
		}
		if layerComplete != nil {
			hardCount = hard.ConflictCount(hardViolations)
		}
		ready := calendarsConfirmed && missingHours == 0 && placed == len(lessons) && len(hardViolations) == 0 && (sch.Semester == nil || !sch.Semester.ReviewRequired)
		if layerComplete != nil {
			ready = *layerComplete && calendarsConfirmed && missingHours == 0 && len(hardViolations) == 0 && (sch.Semester == nil || !sch.Semester.ReviewRequired)
		}
		return scheduleDetail{DatasetVersionID: row.DatasetVersionID.Int64, Archived: row.Archived,
			ChangesFromPrevious: changesFromPrevious, ChangesFromFirstLayer: changesFromFirstLayer,
			TeachingWeeks: teachingWeeks, Ready: ready, Layer: layer, IncludedForms: includedForms, RemainingLessonIDs: remainingLessonIDs, LayerComplete: layerComplete,
			CalendarsConfirmed: calendarsConfirmed,
			MissingDiagnostics: hard.ExplainMissingHours(sch, layer, observedDiagnostics),
			MissingHours:       missingHours, SurplusHours: surplusHours, CourseTerms: courseTerms, Warnings: warnings, Violations: edit.ConvertViolations(p, hardViolations),
			ExternalFacts: scheduleExternalFacts(sch),
			ID:            row.ID, Name: row.Name, CreatedAt: row.CreatedAt.Time,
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

func layerViolationsForForms(vs []hard.Violation, p *engine.Problem, forms []string) []hard.Violation {
	if len(forms) == 0 {
		return vs
	}
	selected := make(map[string]bool, len(forms))
	for _, form := range forms {
		selected[form] = true
	}
	out := make([]hard.Violation, 0, len(vs))
	for _, violation := range vs {
		if violation.Rule != hard.H7Completeness {
			out = append(out, violation)
			continue
		}
		included := false
		for _, lessonIndex := range violation.Lessons {
			if lessonIndex < 0 || int(lessonIndex) >= len(p.Lessons) {
				continue
			}
			for _, unitIndex := range p.Lessons[lessonIndex].Units {
				group := p.Groups[p.Units[unitIndex].Group]
				if selected[group.StudyForm] {
					included = true
					break
				}
			}
		}
		if included {
			out = append(out, violation)
		}
	}
	return out
}

func weightsForSchedule(row db.Schedule) soft.Weights {
	return edit.WeightsForSchedule(row)
}

func weightsSnapshot(w soft.Weights) map[string]float64 {
	out := make(map[string]float64, soft.NumCriteria)
	for c := soft.Criterion(0); c < soft.NumCriteria; c++ {
		out[c.Key()] = w[c]
	}
	return out
}

// A saved result and the rebuilt snapshot can both supply the same
// diagnostic. Collapse duplicates without rewriting history in storage.
func distinctScheduleWarnings(groups []engine.Group, warningLists ...[]string) []string {
	names := make(map[int64]string, len(groups))
	for _, group := range groups {
		names[int64(group.ID)] = group.Name
	}
	seen := make(map[string]bool)
	seenLegacyGroup := make(map[int64]bool)
	var out []string
	for _, warnings := range warningLists {
		for _, warning := range warnings {
			var groupID, itemID int64
			const legacy = "VUC day missing for group %d in curriculum item %d"
			if n, err := fmt.Sscanf(warning, legacy, &groupID, &itemID); err == nil && n == 2 && warning == fmt.Sprintf(legacy, groupID, itemID) {
				if seenLegacyGroup[groupID] {
					continue
				}
				seenLegacyGroup[groupID] = true
				name := names[groupID]
				if name == "" {
					name = fmt.Sprint(groupID)
				}
				warning = fmt.Sprintf("ВУЦ: у группы %s в сохранённой версии не указан день; требуется сверка.", name)
			}
			if !seen[warning] {
				seen[warning] = true
				out = append(out, warning)
			}
		}
	}
	return out
}
