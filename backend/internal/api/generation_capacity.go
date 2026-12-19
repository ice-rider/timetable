package api

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// Caps simultaneously running jobs per API process, not requests in the queue
// or other API replicas. Recovery uses this same pool.
func generationSlots() int {
	return generationSlotsFor(os.Getenv("SOLVER_MAX_ACTIVE_JOBS"), runtime.GOMAXPROCS(0))
}

func generationSlotsFor(config string, procs int) int {
	count, err := strconv.Atoi(strings.TrimSpace(config))
	if err != nil || count <= 0 {
		return 1
	}
	return min(count, 4, max(1, procs))
}
