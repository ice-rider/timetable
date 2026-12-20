package generation

import (
	"runtime"
	"time"
)

// Metrics are phase-local wall times, not additive totals. Overall time also
// includes input loading, diagnostic reports and preview conversion.
type semesterPhaseMetrics struct {
	prepare time.Duration
	search  time.Duration
	verify  time.Duration
	persist time.Duration
}

func resolveSemesterParallelism(opt Options) int {
	// This flag is private and can only be set by the synthetic measurement
	// harness, never by HTTP/CLI options, configuration or recovered checkpoints.
	if opt.experimentalWideSemester && opt.Parallelism > maxParallelSolvers {
		return min(16, opt.Parallelism, runtime.GOMAXPROCS(0), runtime.NumCPU())
	}
	return resolveParallelism(opt.Parallelism)
}
