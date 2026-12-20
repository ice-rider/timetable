package api

import "testing"

func TestGenerationSlotsDefaultsAndClamps(t *testing.T) {
	for _, tc := range []struct {
		setting    string
		cpus, want int
	}{
		{"", 8, 1}, {"invalid", 8, 1}, {"-9", 8, 1}, {"0", 8, 1},
		{" 2 ", 8, 2}, {"4", 2, 2}, {"20", 32, 4}, {"4", 1, 1}, {"2", 0, 1},
	} {
		if got := generationSlotsFor(tc.setting, tc.cpus); got != tc.want {
			t.Errorf("generationSlotsFor(%q,%d)=%d, want %d", tc.setting, tc.cpus, got, tc.want)
		}
	}
	t.Setenv("SOLVER_MAX_ACTIVE_JOBS", "1")
	if got := cap(newJobManager(nil).workers); got != 1 {
		t.Errorf("new job manager pool=%d, want 1", got)
	}
}
