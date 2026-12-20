package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/history/diff"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type candidateVersion struct {
	ID         int64
	ParentID   pgtype.Int8
	ScheduleID int64
	Layer      engine.StudyFormLayer
	Complete   bool
	Residuals  int
}

var layerOrder = [3]engine.StudyFormLayer{
	engine.LayerFullTime, engine.LayerFullTimeAndPartTime, engine.LayerAllForms,
}

func layerChain(ctx context.Context, tx pgx.Tx, scenario, final int64) ([3]candidateVersion, error) {
	out := [3]candidateVersion{}
	for i := len(layerOrder) - 1; i >= 0; i-- {
		var v candidateVersion
		var layer string
		err := tx.QueryRow(ctx, `SELECT id,parent_id,schedule_id,layer,complete,
			CASE WHEN jsonb_typeof(remaining_lesson_ids)='array' THEN jsonb_array_length(remaining_lesson_ids)
			WHEN remaining_lesson_ids='null'::jsonb THEN 0 ELSE -1 END
			FROM planning_versions WHERE scenario_id=$1 AND id=$2 AND kind='layer'`,
			scenario, final).Scan(&v.ID, &v.ParentID, &v.ScheduleID, &layer, &v.Complete, &v.Residuals)
		v.Layer = engine.StudyFormLayer(layer)
		if err != nil || v.Layer != layerOrder[i] || v.ScheduleID <= 0 || !v.ParentID.Valid || v.Residuals < 0 {
			return out, errors.New("saved_v1_v2_v3_lineage_missing_or_invalid")
		}
		out[i], final = v, v.ParentID.Int64
	}
	if out[0].ScheduleID == out[1].ScheduleID || out[1].ScheduleID == out[2].ScheduleID || out[0].ScheduleID == out[2].ScheduleID {
		return out, errors.New("saved_v1_v2_v3_schedule_reused")
	}
	return out, nil
}

type layerReport struct {
	Layer                   engine.StudyFormLayer `json:"layer"`
	SavedComplete           bool                  `json:"saved_complete"`
	CalendarsConfirmed      bool                  `json:"calendars_confirmed"`
	CalendarReviewRequired  bool                  `json:"calendar_review_required"`
	Groups                  int                   `json:"groups"`
	TeachingWeeks           int                   `json:"teaching_weeks"`
	PlacedOccurrences       int                   `json:"placed_occurrences"`
	UnplacedOccurrences     int                   `json:"outstanding_occurrences"`
	OutsideLayerPlacements  int                   `json:"outside_layer_placements"`
	HardViolationsByRule    map[string]int        `json:"hard_violations_by_rule"`
	RequiredHours           int                   `json:"required_academic_hours"`
	ActualHours             int                   `json:"actual_academic_hours"`
	MissingHours            int                   `json:"missing_academic_hours"`
	SurplusHours            int                   `json:"surplus_academic_hours"`
	ExternalVUCItems        int                   `json:"external_vuc_items"`
	MalformedOccurrences    int                   `json:"malformed_occurrences"`
	VUCMismatchGroups       int                   `json:"vuc_mismatch_groups"`
	MismatchedExternalSlots int                   `json:"mismatched_external_slots"`
	CalendarMismatchGroups  int                   `json:"calendar_mismatch_groups"`
}

type layerChanges struct {
	From    engine.StudyFormLayer `json:"from"`
	To      engine.StudyFormLayer `json:"to"`
	Added   int                   `json:"added"`
	Removed int                   `json:"removed"`
	Changed int                   `json:"changed"`
}

func (r *report) checkLayers(ctx context.Context, tx pgx.Tx, q *db.Queries, active pgtype.Int8,
	dataset int64, versions [3]candidateVersion, e evidence, portable seed.PortableDataset, reviewed engine.SemesterConfig) error {
	var ids []int64
	var surplus []int
	var placements [3][]diff.Placement
	var final *engine.Schedule
	for i, v := range versions {
		row, whole, periods, err := store.ReadScheduleSnapshot(ctx, q, active, v.ScheduleID)
		if err != nil || !row.DatasetVersionID.Valid || row.DatasetVersionID.Int64 != dataset {
			return errors.New("saved_layer_snapshot_unreadable_or_wrong_dataset")
		}
		forms, err := v.Layer.Forms()
		if err != nil {
			return errors.New("saved_layer_unknown")
		}
		projected, err := engine.FilterScheduleStudyForms(whole, forms...)
		if err != nil || projected.Semester == nil {
			return errors.New("saved_layer_exact_weeks_unavailable")
		}
		metric := assessLayer(v, whole, projected, portable, reviewed)
		if !workloadMatches(whole.P, portable) || !periodTimesMatch(periods, portable.Periods) || (v.Layer == engine.LayerAllForms && metric.Groups != len(portable.Groups)) {
			r.block("stored_workload_differs_from_reviewed_source")
		}
		r.Layers = append(r.Layers, metric)
		ids, surplus = append(ids, v.ID), append(surplus, metric.SurplusHours)

		suffix := ":" + string(v.Layer)
		expectedScope := engine.FilterSemesterConfig(reviewed, projected.P)
		if !sameOperationalCalendar(projected.Semester.Config, expectedScope) ||
			(v.Layer == engine.LayerAllForms && (!slices.Equal(projected.Semester.Config.Weeks, reviewed.Weeks) ||
				projected.Semester.Config.FirstCycle != reviewed.FirstCycle)) {
			r.block("candidate_semester_rules_differ_from_reviewed_source" + suffix)
		}
		if len(metric.HardViolationsByRule) != 0 {
			r.block("hard_violations" + suffix)
		}
		if metric.MissingHours > 0 || metric.UnplacedOccurrences > 0 || metric.RequiredHours == 0 {
			r.block("workload_incomplete" + suffix)
		}
		if !metric.SavedComplete || v.Residuals != 0 {
			r.block("saved_layer_not_ready" + suffix)
		}
		if metric.OutsideLayerPlacements != 0 || metric.MalformedOccurrences != 0 {
			r.block("unexpected_placements" + suffix)
		}
		if !metric.CalendarsConfirmed || metric.CalendarReviewRequired || metric.CalendarMismatchGroups != 0 {
			r.block("unconfirmed_or_changed_calendars" + suffix)
		}
		if metric.VUCMismatchGroups != 0 || metric.MismatchedExternalSlots != 0 {
			r.block("vuc_or_external_availability_mismatch" + suffix)
		}
		placements[i] = placementDiffRows(projected)
		final = projected
	}
	for _, pair := range [][2]int{{0, 1}, {1, 2}, {0, 2}} {
		before, after := pair[0], pair[1]
		d := diff.Compare(placements[before], placements[after])
		r.Changes = append(r.Changes, layerChanges{layerOrder[before], layerOrder[after], d.Added, d.Removed, d.Changed})
		if d.Removed != 0 {
			r.block("previous_layer_placements_lost")
		}
	}
	if slices.ContainsFunc(surplus, func(n int) bool { return n > 0 }) {
		if e.Surplus == nil || !e.Surplus.Reviewed || !slices.Equal(ids, e.Surplus.VersionIDs) ||
			!slices.Equal(surplus, e.Surplus.Hours) {
			r.block("unreviewed_surplus_hours")
		} else {
			r.warn("surplus_documented_not_approved_by_this_tool")
		}
	}
	if e.Historical == nil {
		r.Info = append(r.Info, "historical_comparison_not_requested")
	} else if !e.Historical.SameAcademicPeriod || e.Historical.SourceID <= 0 || e.AcademicPeriod == "" {
		r.warn("historical_comparison_period_not_confirmed")
	} else if history, err := compareHistory(ctx, tx, dataset, e.Historical.SourceID, final); err != nil {
		r.warn("historical_comparison_unavailable")
	} else {
		r.Historical = &history
		if history.TimeComparable == 0 || history.RoomComparable == 0 {
			r.warn("historical_comparison_coverage_limited")
		}
	}
	return nil
}

func assessLayer(v candidateVersion, whole, s *engine.Schedule, portable seed.PortableDataset, reviewed engine.SemesterConfig) layerReport {
	out := layerReport{
		Layer: v.Layer, SavedComplete: v.Complete, CalendarsConfirmed: s.Semester.CalendarsConfirmed(s.P),
		CalendarReviewRequired: s.Semester.ReviewRequired, Groups: len(s.P.Groups), TeachingWeeks: len(s.Semester.Config.Weeks),
		HardViolationsByRule: map[string]int{},
	}
	for i, lesson := range whole.P.Lessons {
		if _, ok := s.P.LessonIndex(lesson.ID); !ok && whole.Assignment(int32(i)).Placed {
			out.OutsideLayerPlacements++
		}
	}
	for _, issue := range hard.Check(s, nil) {
		// Completeness is reported separately so a missing event is not
		// misleadingly counted as a teacher, group, or room collision.
		if issue.Rule != hard.H7Completeness {
			out.HardViolationsByRule[issue.Rule.String()]++
		}
	}
	out.UnplacedOccurrences = len(hard.OutstandingLessonIDs(s))
	measureHours(s, &out)
	preparedDays := map[string]string{}
	for _, g := range portable.Groups {
		preparedDays[strings.TrimSpace(g.Key)] = g.VUCDay
	}
	for _, g := range s.P.Groups {
		want, ok := reviewed.GroupCalendars[g.CalendarKey]
		got, gotOK := s.Semester.Config.GroupCalendars[g.CalendarKey]
		if !ok || !gotOK || !sameCalendar(got, want) || !want.CanApprove() {
			out.CalendarMismatchGroups++
		}
		day, exists := preparedDays[g.Name]
		if !exists || g.VUCDay != day {
			out.VUCMismatchGroups++
		}
	}
	out.MismatchedExternalSlots = compareExternalSlots(s.P, portable)
	return out
}

func measureHours(s *engine.Schedule, out *layerReport) {
	type itemCoverage struct {
		required, actual int
		external         bool
	}
	items := map[int64]itemCoverage{}
	for i, lesson := range s.P.Lessons {
		plan := s.Semester.Plans[i]
		a := s.Assignment(int32(i))
		coverage := items[lesson.Item]
		coverage.required = max(coverage.required, lesson.SemesterHours)
		coverage.external = coverage.external || plan.EventKind == "external_vuc"
		if a.Placed {
			if plan.Duration == 0 || a.Duration == 0 || a.Weeks == 0 || a.Weeks&^s.Semester.Mask != 0 {
				out.MalformedOccurrences++
			} else if !s.LessonRequiresRoom(int32(i)) || a.Room != engine.None {
				out.PlacedOccurrences++
				coverage.actual += 2 * a.Length() * len(a.TeachingWeeks())
			}
		}
		items[lesson.Item] = coverage
	}
	for _, item := range items {
		if item.external {
			out.ExternalVUCItems++
			if item.actual != 0 {
				out.MalformedOccurrences++
			}
			continue
		}
		out.RequiredHours += item.required
		out.ActualHours += item.actual
		out.MissingHours += max(0, item.required-item.actual)
		out.SurplusHours += max(0, item.actual-item.required)
	}
}

func sameCalendar(a, b calendar.GroupCalendar) bool {
	return a.Key == b.Key && a.StartDate == b.StartDate && a.EndDate == b.EndDate &&
		a.FirstCycle == b.FirstCycle && a.Mode == b.Mode && a.Confirmed == b.Confirmed &&
		slices.Equal(a.Weeks, b.Weeks) && maps.Equal(a.WeekStarts, b.WeekStarts) &&
		slices.Equal(a.ExcludedDates, b.ExcludedDates)
}

func compareExternalSlots(p *engine.Problem, portable seed.PortableDataset) int {
	keys := map[string]string{}
	keyCount := map[string]int{}
	for _, teacher := range portable.Teachers {
		name := strings.TrimSpace(teacher.ShortName)
		if name == "" {
			name = strings.TrimSpace(teacher.FullName)
		}
		keys[teacher.Key] = name
		keyCount[name]++
	}
	inputTeachers := map[string][]engine.Teacher{}
	for _, teacher := range p.Teachers {
		inputTeachers[teacher.Name] = append(inputTeachers[teacher.Name], teacher)
	}
	mismatches := 0
	for _, block := range portable.ExternalTeacherBlocks {
		name, ok := keys[block.Teacher]
		actual := inputTeachers[name]
		if !ok || keyCount[name] != 1 || len(actual) != 1 || block.Day < 0 ||
			block.Day >= int(p.Grid.Days) || block.Period < 1 || block.Period > int(p.Grid.PeriodsPerDay) {
			mismatches++
			continue
		}
		cells := p.Grid.Cells(domain.Slot{Day: domain.Day(block.Day), Period: uint8(block.Period), Parity: domain.EveryWeek})
		for _, cell := range cells {
			if cell >= len(actual[0].Avail) || actual[0].Avail[cell] != engine.Unavailable {
				mismatches++
				break
			}
		}
	}
	return mismatches
}

func placementDiffRows(s *engine.Schedule) []diff.Placement {
	out := make([]diff.Placement, 0, len(s.P.Lessons))
	for i, lesson := range s.P.Lessons {
		a := s.Assignment(int32(i))
		if !a.Placed {
			continue
		}
		row := diff.Placement{
			LessonID: int64(lesson.ID), Placed: true, Day: int(a.Slot.Day),
			Period: int(a.Slot.Period), Parity: a.Slot.Parity.String(), Weeks: a.TeachingWeeks(),
		}
		if a.Room != engine.None {
			row.RoomID = int64(s.P.Rooms[a.Room].ID)
		}
		for _, unitIndex := range lesson.Units {
			unit := s.P.Units[unitIndex]
			row.Audience = append(row.Audience, s.P.Groups[unit.Group].Name+"/"+s.P.DivisionName(unit.Division)+"/"+strconv.Itoa(int(unit.Part)))
		}
		for _, teacherIndex := range lesson.Teachers {
			row.TeacherIDs = append(row.TeacherIDs, int64(s.P.Teachers[teacherIndex].ID))
		}
		slices.Sort(row.Audience)
		slices.Sort(row.TeacherIDs)
		out = append(out, row)
	}
	return out
}

func sameOperationalCalendar(a, b engine.SemesterConfig) bool {
	// Week axes and group-date snapshots are checked separately, since
	// earlier layers may legitimately use a subset of the full axis.
	fields := func(c engine.SemesterConfig) engine.SemesterConfig {
		return engine.SemesterConfig{
			SecondHalf: c.SecondHalf, Rules: c.Rules, Fixed: c.Fixed,
			RoomEquipment: c.RoomEquipment, RequiredEquipment: c.RequiredEquipment,
			PartTime: c.PartTime, Alternating: c.Alternating, StandaloneLabs: c.StandaloneLabs,
		}
	}
	x, _ := json.Marshal(fields(a))
	y, _ := json.Marshal(fields(b))
	return string(x) == string(y)
}
