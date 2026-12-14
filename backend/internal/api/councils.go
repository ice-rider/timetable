package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/councils"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

type councilMeeting struct {
	Council      string  `json:"council,omitempty"`
	Teacher      string  `json:"teacher"`
	Date         string  `json:"date,omitempty"`
	Weekday      *int    `json:"weekday,omitempty"`
	WeeksOfMonth []int   `json:"weeks_of_month,omitempty"`
	Periods      []uint8 `json:"periods,omitempty"`
	Start        int     `json:"start_minute,omitempty"`
	End          int     `json:"end_minute,omitempty"`
}

type councilImport struct {
	Workbook []byte           `json:"workbook,omitempty"`
	Source   string           `json:"source"`
	From     string           `json:"from"`
	To       string           `json:"to"`
	Meetings []councilMeeting `json:"meetings"`
	dates    []time.Time
}

func (in *councilImport) validate() error {
	var v validator
	v.code("source", in.Source)
	start, e1 := time.Parse(time.DateOnly, in.From)
	end, e2 := time.Parse(time.DateOnly, in.To)
	if e1 != nil || e2 != nil || end.Before(start) || end.Sub(start) > 365*24*time.Hour {
		v.addf("from/to", "expected a date range of at most 366 days")
	} else {
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			in.dates = append(in.dates, day)
		}
	}
	if in.Meetings == nil || len(in.Meetings) > 500 {
		v.addf("meetings", "expected an array with at most 500 rows")
	}
	for i := range in.Meetings {
		row := &in.Meetings[i]
		v.text("teacher", &row.Teacher, 0, maxNameLen)
		v.text("council", &row.Council, 0, maxNameLen)
		if (row.Teacher == "") == (row.Council == "") || row.Council != "" && len(in.Workbook) == 0 {
			v.addf("meetings", "each row needs a teacher or a council from the workbook")
		}
		if (row.Date == "") == (row.Weekday == nil) || row.Date != "" && len(row.WeeksOfMonth) > 0 {
			v.addf("meetings", "each meeting requires a date or a weekday recurrence")
		}
	}
	return v.err()
}

type councilFinding struct {
	Sheet  string `json:"sheet,omitempty"`
	Row    int    `json:"row"`
	Status string `json:"status"`
	Slots  int    `json:"slots"`
}

func (s *server) replaceCouncilAvailability(w http.ResponseWriter, r *http.Request) {
	var in councilImport
	if err := httpx.DecodeJSON(w, r, &in, maxDatasetBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Invalid council import request.")
		return
	}
	if err := in.validate(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	members := make(map[string][]councils.Member)
	if len(in.Workbook) > 0 {
		book, err := sheet.Read(in.Workbook)
		if err != nil {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Could not read the council workbook.")
			return
		}
		rows, err := councils.Members(book)
		if err != nil {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
			return
		}
		for _, row := range rows {
			key := domain.NormalizeDepartmentAlias(row.Council)
			members[key] = append(members[key], row)
		}
	}
	source := "council:" + in.Source
	s.mutate(w, r, mutation{entity: "council_availability", entityID: source, op: opWrite, status: http.StatusOK,
		run: func(ctx context.Context, q *db.Queries, event *store.Change) (any, error) {
			teachers, err := activeTeacherNames(ctx, q)
			if err != nil {
				return nil, err
			}
			periodRows, err := q.ListPeriods(ctx)
			if err != nil {
				return nil, err
			}
			periods := mapSlice(periodRows, func(p db.Period) councils.Period {
				const minute = 60 * 1000000
				return councils.Period{Number: uint8(p.Number), Start: int(p.StartsAt.Microseconds / minute), End: int(p.EndsAt.Microseconds / minute)}
			})
			if err = q.ClearDatedTeacherBlockSource(ctx, source); err != nil {
				return nil, err
			}
			out := make([]councilFinding, 0, len(in.Meetings))
			for i, row := range in.Meetings {
				meeting := councils.Meeting{Date: row.Date, WeeksOfMonth: row.WeeksOfMonth, Periods: row.Periods, Start: row.Start, End: row.End}
				if row.Weekday != nil {
					meeting.Weekday = time.Weekday(*row.Weekday)
				}
				slots, err := councils.Slots(meeting, in.dates, periods)
				if err != nil {
					var v validator
					v.addf("meetings", "row %d: %s", i+1, err)
					return nil, v.err()
				}
				rows := []councils.Member{{Teacher: row.Teacher, Row: i + 1}}
				if row.Council != "" {
					rows = members[domain.NormalizeDepartmentAlias(row.Council)]
					if len(rows) == 0 {
						out = append(out, councilFinding{Row: i + 1, Status: "unknown_council"})
					}
				}
				for _, member := range rows {
					finding, err := importCouncilMember(ctx, q, source, teachers, member, slots)
					if err != nil {
						return nil, err
					}
					out = append(out, finding)
				}
			}
			event.After = map[string]int{"rows": len(out)}
			return out, nil
		}})
}

func importCouncilMember(ctx context.Context, q *db.Queries, source string, teachers map[string][]int64, member councils.Member, slots []councils.Slot) (councilFinding, error) {
	ids := teachers[domain.NormalizeDepartmentAlias(member.Teacher)]
	finding := councilFinding{Sheet: member.Sheet, Row: member.Row, Status: "outside_workload"}
	switch len(ids) {
	case 0:
		if member.Teacher == "" {
			finding.Status = "missing_teacher"
		}
	case 1:
		finding.Status = "imported"
		finding.Slots = len(slots)
		for _, slot := range slots {
			if err := q.AddDatedTeacherBlock(ctx, db.AddDatedTeacherBlockParams{TeacherID: ids[0], Source: source, Date: slot.Date, Period: int16(slot.Period)}); err != nil {
				return councilFinding{}, err
			}
		}
	default:
		finding.Status = "ambiguous"
	}
	return finding, nil
}

func activeTeacherNames(ctx context.Context, q *db.Queries) (map[string][]int64, error) {
	items, err := q.ListCurriculumItems(ctx)
	if err != nil {
		return nil, err
	}
	team, err := q.ListAdditionalTeachers(ctx)
	if err != nil {
		return nil, err
	}
	teachers, err := q.ListTeachers(ctx)
	if err != nil {
		return nil, err
	}
	active := make(map[int64]bool)
	for _, item := range items {
		active[item.TeacherID] = true
	}
	for _, member := range team {
		active[member.TeacherID] = true
	}
	byName := make(map[string][]int64)
	for _, t := range teachers {
		if !active[t.ID] {
			continue
		}
		for _, name := range []string{t.FullName, t.ShortName} {
			key := domain.NormalizeDepartmentAlias(name)
			if key != "" && !slices.Contains(byName[key], t.ID) {
				byName[key] = append(byName[key], t.ID)
			}
		}
	}
	return byName, nil
}
