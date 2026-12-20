package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	historydiff "github.com/istu-pro-dev/timetable/backend/internal/history/diff"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

type versionComparison struct {
	LeftVersionID       int64               `json:"left_version_id"`
	RightVersionID      int64               `json:"right_version_id"`
	DatasetCompatible   bool                `json:"dataset_compatible"`
	CalendarCompatible  bool                `json:"calendar_compatible"`
	CompatibilityReason string              `json:"compatibility_reason,omitempty"`
	TeachingWeeks       []int               `json:"teaching_weeks,omitempty"`
	WeekParities        []weekParity        `json:"week_parities,omitempty"`
	Days                int                 `json:"days,omitempty"`
	PeriodsPerDay       int                 `json:"periods_per_day,omitempty"`
	Changes             *historydiff.Result `json:"changes,omitempty"`
	LeftMetrics         *comparisonMetrics  `json:"left_metrics,omitempty"`
	RightMetrics        *comparisonMetrics  `json:"right_metrics,omitempty"`
}

type comparisonMetrics struct {
	SoftPenalty    float64          `json:"soft_penalty"`
	HardViolations int              `json:"hard_violations"`
	Violations     []edit.Violation `json:"violations"`
}

type weekParity struct {
	Week  int    `json:"week"`
	Cycle string `json:"cycle"`
}

func (s *server) compareScenarioVersions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	s.compareScenarioVersionsFor(w, r, p.UserID)
}

// Only the explicitly cross-owner MCP read adapter may resolve a different
// owner. Neither the web API nor any mutation uses caller-supplied ownership.
func (s *server) compareScenarioVersionsFor(w http.ResponseWriter, r *http.Request, readOwner int64) {
	scenarioID, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	leftParam, err := queryID(r, "left_version_id")
	if err != nil || !leftParam.Valid {
		if err == nil {
			err = badRequest("query parameter \"left_version_id\" is required")
		}
		s.writeError(w, err, opRead)
		return
	}
	rightParam, err := queryID(r, "right_version_id")
	if err != nil || !rightParam.Valid {
		if err == nil {
			err = badRequest("query parameter \"right_version_id\" is required")
		}
		s.writeError(w, err, opRead)
		return
	}
	leftID, rightID := leftParam.Int64, rightParam.Int64
	if leftID == rightID {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "choose two different versions")
		return
	}
	versions, err := planning.Tree(r.Context(), s.store, readOwner, scenarioID)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario"), opRead)
		return
	}
	versionSchedules := make(map[int64]int64, len(versions))
	versionLayers := make(map[int64]string, len(versions))
	for _, v := range versions {
		if v.ScheduleID != nil {
			versionSchedules[v.ID] = *v.ScheduleID
			versionLayers[v.ID] = v.Layer
		}
	}
	leftSchedule, leftOK := versionSchedules[leftID]
	rightSchedule, rightOK := versionSchedules[rightID]
	if !leftOK || !rightOK {
		s.writeError(w, orNotFound(pgx.ErrNoRows, "scenario version with schedule"), opRead)
		return
	}
	leftRow, left, _, err := s.store.ReadSchedule(r.Context(), leftSchedule)
	if err != nil {
		s.writeError(w, orNotFound(err, "schedule"), opRead)
		return
	}
	rightRow, right, _, err := s.store.ReadSchedule(r.Context(), rightSchedule)
	if err != nil {
		s.writeError(w, orNotFound(err, "schedule"), opRead)
		return
	}
	out := versionComparison{LeftVersionID: leftID, RightVersionID: rightID}
	if !leftRow.DatasetVersionID.Valid || !rightRow.DatasetVersionID.Valid || leftRow.DatasetVersionID.Int64 != rightRow.DatasetVersionID.Int64 {
		out.CompatibilityReason = "incompatible_dataset_versions"
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out.DatasetCompatible = true
	leftCalendar, err := calendarSignature(leftRow.TeachingCalendar)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	rightCalendar, err := calendarSignature(rightRow.TeachingCalendar)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if !reflect.DeepEqual(leftCalendar, rightCalendar) {
		out.CompatibilityReason = "incompatible_teaching_calendars"
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	out.CalendarCompatible = true
	out.TeachingWeeks = append([]int(nil), leftCalendar.Weeks...)
	out.WeekParities = weekParityMap(leftCalendar.Weeks, leftCalendar.FirstCycle)
	out.Days = int(left.P.Grid.Days)
	out.PeriodsPerDay = int(left.P.Grid.PeriodsPerDay)
	changes := historydiff.Compare(placements(left), placements(right))
	out.Changes = &changes
	leftMetrics := metrics(left, leftRow, versionLayers[leftID])
	rightMetrics := metrics(right, rightRow, versionLayers[rightID])
	out.LeftMetrics = &leftMetrics
	out.RightMetrics = &rightMetrics
	httpx.WriteJSON(w, http.StatusOK, out)
}

type calendarSnapshot struct {
	Weeks          []int
	FirstCycle     string
	GroupCalendars map[string]any
}

func weekParityMap(weeks []int, firstCycle string) []weekParity {
	out := make([]weekParity, 0, len(weeks))
	first := "odd"
	if firstCycle == "B" {
		first = "even"
	}
	for i, week := range weeks {
		cycle := first
		if i%2 == 1 {
			if first == "odd" {
				cycle = "even"
			} else {
				cycle = "odd"
			}
		}
		out = append(out, weekParity{Week: week, Cycle: cycle})
	}
	return out
}

func calendarSignature(raw []byte) (calendarSnapshot, error) {
	if len(raw) == 0 {
		return calendarSnapshot{}, nil
	}
	var snapshot engine.SemesterSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return calendarSnapshot{}, err
	}
	data, err := json.Marshal(snapshot.Config.GroupCalendars)
	if err != nil {
		return calendarSnapshot{}, err
	}
	var calendars map[string]any
	if err = json.Unmarshal(data, &calendars); err != nil {
		return calendarSnapshot{}, err
	}
	return calendarSnapshot{Weeks: snapshot.Config.Weeks, FirstCycle: snapshot.Config.FirstCycle, GroupCalendars: calendars}, nil
}

func placements(sch *engine.Schedule) []historydiff.Placement {
	assignments := sch.Assignments()
	out := make([]historydiff.Placement, 0, len(assignments))
	for i, a := range assignments {
		lesson := sch.P.Lessons[i]
		row := historydiff.Placement{LessonID: int64(lesson.ID), Placed: a.Placed}
		for _, unit := range lesson.Units {
			if unit >= 0 && int(unit) < len(sch.P.Units) {
				member := sch.P.Units[unit]
				groupID := sch.P.Groups[member.Group].ID
				if member.Division < 0 {
					row.Audience = append(row.Audience, fmt.Sprintf("%d", groupID))
				} else {
					row.Audience = append(row.Audience, fmt.Sprintf("%d:%s:%d", groupID, sch.P.DivisionName(member.Division), member.Part))
				}
			}
		}
		for _, teacher := range lesson.Teachers {
			row.TeacherIDs = append(row.TeacherIDs, int64(sch.P.Teachers[teacher].ID))
		}
		sort.Strings(row.Audience)
		sort.Slice(row.TeacherIDs, func(i, j int) bool { return row.TeacherIDs[i] < row.TeacherIDs[j] })
		if a.Placed {
			row.Day = int(a.Slot.Day)
			row.Period = int(a.Slot.Period)
			row.Parity = a.Slot.Parity.String()
			for week := uint(0); week < 64; week++ {
				if a.Weeks&(uint64(1)<<week) != 0 {
					row.Weeks = append(row.Weeks, int(week+1))
				}
			}
			if a.Room >= 0 && int(a.Room) < len(sch.P.Rooms) {
				row.RoomID = int64(sch.P.Rooms[a.Room].ID)
			}
		}
		out = append(out, row)
	}
	return out
}

func metrics(sch *engine.Schedule, row db.Schedule, layer string) comparisonMetrics {
	violations := hard.Check(sch, nil)
	if layer != "" {
		if forms, err := engine.StudyFormLayer(layer).Forms(); err == nil {
			violations = layerViolationsForForms(violations, sch.P, forms)
		}
	}
	weights := weightsForSchedule(row)
	return comparisonMetrics{HardViolations: hard.ConflictCount(violations), Violations: edit.ConvertViolations(sch.P, violations), SoftPenalty: soft.New(sch.P).Full(sch).Total(weights)}
}
