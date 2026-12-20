package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/history/matching"
	"github.com/jackc/pgx/v5"
)

type historicalReport struct {
	TotalRows       int `json:"total_rows"`
	ManuallyMatched int `json:"manually_confirmed_matched_rows"`
	PlacedMatched   int `json:"placed_matched_rows"`
	TimeComparable  int `json:"slot_comparable_rows"`
	TimeUnchanged   int `json:"slot_unchanged_rows"`
	DateComparable  int `json:"dated_comparable_rows"`
	DateUnchanged   int `json:"dated_unchanged_rows"`
	RoomComparable  int `json:"room_comparable_rows"`
	RoomUnchanged   int `json:"room_unchanged_rows"`
}

func compareHistory(ctx context.Context, tx pgx.Tx, dataset, source int64, s *engine.Schedule) (historicalReport, error) {
	out := historicalReport{}
	if s == nil || s.Semester == nil {
		return out, errors.New("no final snapshot")
	}
	var sourceDataset int64
	if err := tx.QueryRow(ctx, "SELECT dataset_version_id FROM historical_sources WHERE id=$1", source).Scan(&sourceDataset); err != nil || sourceDataset != dataset {
		return out, errors.New("history not bound to the reviewed dataset")
	}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM historical_matches WHERE source_id=$1", source).Scan(&out.TotalRows); err != nil {
		return out, err
	}
	activities := make(map[string]int32, len(s.P.Lessons))
	for i, item := range matching.ActivitiesFromProblem(s.P) {
		activities[item.ID] = int32(i)
	}
	rows, err := tx.Query(ctx, `SELECT activity_id,historical FROM historical_matches
		WHERE source_id=$1 AND dataset_version_id=$2 AND state='confirmed' AND manual AND activity_id IS NOT NULL`, source, dataset)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var activity string
		var raw []byte
		if err := rows.Scan(&activity, &raw); err != nil {
			return out, err
		}
		out.ManuallyMatched++
		i, exists := activities[activity]
		if !exists {
			continue
		}
		a := s.Assignment(i)
		if !a.Placed {
			continue
		}
		out.PlacedMatched++
		var historical matching.Historical
		if err := json.Unmarshal(raw, &historical); err != nil {
			return out, err
		}
		day, dayErr := domain.ParseDay(historical.Day)
		if historical.Date != nil && dayErr != nil {
			day = domain.Day((int(historical.Date.Weekday()) + 6) % 7)
			dayErr = nil
		}
		validSlot := dayErr == nil && historical.Period >= 1 && historical.Period <= int(s.P.Grid.PeriodsPerDay)
		sameSlot := validSlot && day == a.Slot.Day && historical.Period == int(a.Slot.Period)
		if validSlot {
			out.TimeComparable++
			if sameSlot {
				out.TimeUnchanged++
			}
		}
		if validSlot && historical.Date != nil {
			// A slot-only match is not an exact-date match. Count dates
			// only when both sides expose one in the reviewed period.
			out.DateComparable++
			if sameSlot && hasTeachingDate(s, i, *historical.Date) {
				out.DateUnchanged++
			}
		}
		if a.Room != engine.None && strings.TrimSpace(historical.Room) != "" && strings.TrimSpace(s.P.Rooms[a.Room].Name) != "" {
			out.RoomComparable++
			if strings.EqualFold(strings.TrimSpace(historical.Room), strings.TrimSpace(s.P.Rooms[a.Room].Name)) {
				out.RoomUnchanged++
			}
		}
	}
	return out, rows.Err()
}

func hasTeachingDate(s *engine.Schedule, lesson int32, date time.Time) bool {
	a := s.Assignment(lesson)
	want := date.Format(time.DateOnly)
	for _, week := range a.TeachingWeeks() {
		matched := len(s.P.Lessons[lesson].Units) > 0
		for _, unitIndex := range s.P.Lessons[lesson].Units {
			group := s.P.Groups[s.P.Units[unitIndex].Group]
			cal, ok := s.Semester.Config.GroupCalendars[group.CalendarKey]
			start, err := time.Parse(time.DateOnly, cal.WeekStarts[week])
			if !ok || err != nil || !cal.HasTeachingDay(week, int(a.Slot.Day)) ||
				start.AddDate(0, 0, int(a.Slot.Day)).Format(time.DateOnly) != want {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}
