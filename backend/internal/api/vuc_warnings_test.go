package api

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestDistinctScheduleWarningsKeepsGroupNamesAndNonVUCWarnings(t *testing.T) {
	old := []string{"another warning", "VUC day missing for group 21 in curriculum item 1", "VUC day missing for group 21 in curriculum item 2"}
	fresh := []string{"another warning", "different warning", "VUC day missing for group 21 in curriculum item 3"}
	want := []string{"another warning", "ВУЦ: у группы ГРУППА-21 в сохранённой версии не указан день; требуется сверка.", "different warning"}
	actual := distinctScheduleWarnings([]engine.Group{{ID: 21, Name: "ГРУППА-21"}}, old, fresh)
	if !slices.Equal(actual, want) {
		t.Fatalf("warnings = %q, want %q", actual, want)
	}
}

func TestRequiredVUCWorkbookDaysIgnorePureNonFullTimeAndUnrelated(t *testing.T) {
	ds := seed.PortableDataset{
		Groups: []seed.PortableGroup{
			{Key: "full", StudyForm: "очная"}, {Key: "part", StudyForm: "part_time"},
			{Key: "remote", StudyForm: "correspondence"}, {Key: "mixed_remote", StudyForm: "correspondence"},
			{Key: "unrelated", StudyForm: "full_time"}, {Key: "uncertain"},
		},
		Disciplines: []seed.PortableDiscipline{{Key: "vuc", Name: " ОСНОВЫ   ВОЕННОЙ ПОДГОТОВКИ "}, {Key: "other", Name: "Other"}},
		CurriculumItems: []seed.PortableCurriculumItem{
			{Discipline: "vuc", Audience: []seed.PortableAudience{{Group: "full"}}},
			{Discipline: "vuc", Audience: []seed.PortableAudience{{Group: "part"}}},
			{Discipline: "vuc", Audience: []seed.PortableAudience{{Group: "remote"}}},
			{Discipline: "vuc", Audience: []seed.PortableAudience{{Group: "full"}, {Group: "mixed_remote"}}},
			{Discipline: "vuc", Audience: []seed.PortableAudience{{Group: "uncertain"}}},
			{Discipline: "other", Audience: []seed.PortableAudience{{Group: "unrelated"}}},
		},
	}
	got := requiredVUCWorkbookDays(ds)
	if len(got) != 3 || !got["full"] || !got["mixed_remote"] || !got["uncertain"] {
		t.Fatalf("required group coverage = %v", got)
	}
}
