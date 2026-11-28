package domain

import (
	"slices"
	"strings"
	"time"
)

// CheckTiming is how long a check takes in this project, learned from its
// recent real runs (skips and reused passes do not count).
type CheckTiming struct {
	Runs   int           `json:"runs"`
	Median time.Duration `json:"median"`
	P90    time.Duration `json:"p90"`
}

// MinTimingRuns is how many runs a timing needs before it is trusted.
const MinTimingRuns = 5

// LearnCheckTimings groups the runs by check.
func LearnCheckTimings(results []CheckResult) map[string]CheckTiming {
	by := map[string][]time.Duration{}
	for _, r := range results {
		if r.Reused || r.Duration <= 0 || strings.HasPrefix(r.Summary, "skipped") {
			continue
		}
		by[r.Check] = append(by[r.Check], r.Duration)
	}
	out := map[string]CheckTiming{}
	for n, ds := range by {
		slices.Sort(ds)
		out[n] = CheckTiming{Runs: len(ds), Median: ds[len(ds)/2], P90: ds[min(len(ds)-1, len(ds)*9/10)]}
	}
	return out
}
