package store

import (
	"context"
	"fmt"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func (s *Store) loadExternalPE(ctx context.Context, in *engine.Input) error {
	rows, err := s.ListExternalPE(ctx)
	if err != nil {
		return fmt.Errorf("load external OFP blocks: %w", err)
	}
	if len(rows) == 0 {
		return nil
	} // Keep legacy projections and snapshots unchanged.
	for _, row := range rows {
		teacherIDs := make([]domain.TeacherID, 0, len(row.TeacherIDs))
		for _, teacher := range row.TeacherIDs {
			teacherIDs = append(teacherIDs, domain.TeacherID(teacher))
		}
		in.ExternalPE = append(in.ExternalPE, engine.ExternalPEInput{
			SourceID: row.SourceID, Sheet: row.Sheet, SourceRow: row.Row, DeclaredPeriod: int(row.DeclaredPeriod), Day: domain.Day(row.Day), Weeks: uint64(row.Weeks),
			StartMinute: int(row.StartMinute), EndMinute: int(row.EndMinute),
			Audience: domain.Audience{domain.Member{Group: domain.GroupID(row.GroupID), Division: row.Division, Part: uint8(row.Part)}},
			Teachers: teacherIDs,
		})
	}
	times, err := s.ListPeriods(ctx)
	if err != nil {
		return fmt.Errorf("load exact bell times: %w", err)
	}
	for _, t := range times {
		in.PeriodTimes = append(in.PeriodTimes, engine.PeriodTime{
			Period: int(t.Number), StartMinute: int(t.StartsAt.Microseconds / 60_000_000), EndMinute: int(t.EndsAt.Microseconds / 60_000_000),
		})
	}
	return nil
}
