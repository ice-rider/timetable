package generation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/jackc/pgx/v5"
)

func (s *Service) applyPinnedCourseTerms(ctx context.Context, cfg *engine.SemesterConfig, scenario int64) error {
	var raw []byte
	err := s.st.Pool().QueryRow(ctx, `SELECT terms FROM planning_course_terms WHERE scenario_id=$1`, scenario).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		// Pre-editor scenario: never reach into the current dataset draft.
		return nil
	}
	if err != nil {
		return fmt.Errorf("load pinned course terms: %w", err)
	}
	if err := json.Unmarshal(raw, &cfg.CourseTerms); err != nil {
		return fmt.Errorf("decode pinned course terms: %w", err)
	}
	return nil
}
