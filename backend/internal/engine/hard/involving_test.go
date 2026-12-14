package hard_test

import (
	"math/rand/v2"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/enginetest"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
)

func TestCheckInvolvingMatchesFullCheck(t *testing.T) {
	r := rand.New(rand.NewPCG(41, 59))
	p, err := engine.NewProblem(enginetest.RandomInput(r, 400))
	if err != nil {
		t.Fatal(err)
	}
	s := enginetest.RandomSchedule(r, p)
	policy := hard.Policy{hard.H7Completeness: hard.Off}
	full := hard.Check(s, policy)
	for range 500 {
		l := int32(r.IntN(len(p.Lessons)))
		got := hard.CheckInvolving(s, policy, l)
		want := hard.Involving(full, l)
		if !sameViolations(got, want) {
			t.Fatalf("lesson %d: scoped check differs\ngot:  %+v\nwant: %+v", l, got, want)
		}
	}
}
