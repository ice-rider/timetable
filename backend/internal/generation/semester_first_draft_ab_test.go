package generation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/layered"
)

func TestFirstDraftAB(t *testing.T) {
	if os.Getenv("TT_FIRST_DRAFT_AB") != "1" {
		t.Skip("opt-in comparative experiment")
	}
	type cell struct{ group, week, day, period int }
	for _, groups := range []int{12, 24} {
		p, cfg := syntheticSemesterFixture(t, groups)
		for i := range p.Groups {
			g := &p.Groups[i]
			g.StudyForm, g.EducationLevel, g.Course = "full_time", "bachelor", i%6+1
			switch i % 6 {
			case 4:
				g.EducationLevel, g.Course = "master", 1
			case 5:
				if groups == 24 {
					g.StudyForm, g.EducationLevel, g.Course = "part_time", "master", 2
				} else {
					g.EducationLevel, g.Course = "master", 2
				}
			}
		}
		w := soft.DefaultWeights()
		if os.Getenv("TT_FIRST_DRAFT_AB_STRONG") == "1" {
			w[soft.StudyPeriod] = 10
		}
		t.Logf("AB_PROFILE groups=%d study_period=%g", groups, w[soft.StudyPeriod])
		// Parent uses the common legacy path, so it is the same input in both trees.
		legacy, err := compiler.Compile(t.Context(), p, cfg)
		if err != nil {
			t.Fatal(err)
		}
		parent := semesterWorker(t.Context(), p, legacy.Semester, legacy.Tasks, Options{MaxSteps: 1, Weights: &w}, 41, false, nil).s.Assignments()
		for i := range parent {
			if groups == 12 || i%4 != 0 {
				parent[i] = engine.Assignment{}
			}
		}
		parentJSON, err := json.Marshal(parent)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("AB_PARENT groups=%d hash=%x", groups, sha256.Sum256(parentJSON))
		cfg.ExactStudyPeriod = true
		cp, err := compiler.Compile(t.Context(), p, cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, seed := range []uint64{7, 77, 197} {
			for _, steps := range []int64{1, 20} {
				t.Run(fmt.Sprintf("groups%d/seed%d/steps%d", groups, seed, steps), func(t *testing.T) {
					start := time.Now()
					best := semesterWorker(t.Context(), p, cp.Semester, cp.Tasks,
						Options{MaxSteps: steps, Weights: &w, InitialAssignments: parent}, seed, false, nil)
					elapsed := time.Since(start)
					if best.steps != steps {
						t.Fatalf("executed %d steps, expected %d", best.steps, steps)
					}
					a := best.s.Assignments()
					seen := map[cell]bool{}
					for i, assignment := range a {
						if !assignment.Placed {
							continue
						}
						for _, unit := range p.Lessons[i].Units {
							g := int(p.Units[unit].Group)
							for _, week := range assignment.TeachingWeeks() {
								for block := 0; block < max(1, int(assignment.Duration)); block++ {
									seen[cell{g, week, int(assignment.Slot.Day), int(assignment.Slot.Period) + block}] = true
								}
							}
						}
					}
					var junior, juniorTarget, master, masterTarget, c4, c4Periods int
					for c := range seen {
						g := p.Groups[c.group]
						if g.StudyForm != "full_time" {
							continue
						}
						switch {
						case g.EducationLevel == "master":
							master++
							if c.period >= 6 && c.period <= 7 {
								masterTarget++
							}
						case g.EducationLevel == "bachelor" && g.Course <= 3:
							junior++
							if c.period <= 3 {
								juniorTarget++
							}
						case g.EducationLevel == "bachelor" && g.Course == 4:
							c4++
							c4Periods += c.period
						}
					}
					missing, _ := hard.MissingSemesterHours(best.s)
					conflicts := hard.ConflictCount(hard.Check(best.s, nil))
					score := soft.New(p).Full(best.s)
					move := layered.Compare(p, parent, a)
					t.Logf("AB groups=%d seed=%d attempts=%d placed=%d missing=%d conflicts=%d junior=%d/%d master=%d/%d course4sum=%d/%d windows=%d subgroup=%d parentMoves=%d parentWeeks=%d soft=%.2f elapsed=%s",
						groups, seed, steps, placedCount(a), missing, conflicts, juniorTarget, junior,
						masterTarget, master, c4Periods, c4, score[soft.Gaps], score[soft.SubgroupGaps],
						move.ChangedLessons, move.ChangedWeeks, score.Total(w), elapsed)
				})
			}
		}
	}
}
