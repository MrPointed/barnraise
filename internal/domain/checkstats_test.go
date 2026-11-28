package domain

import (
	"testing"
	"time"
)

func TestLearnCheckTimings(t *testing.T) {
	var rs []CheckResult
	for i := 1; i <= 10; i++ {
		rs = append(rs, CheckResult{Check: "main", Duration: time.Duration(i) * time.Minute})
	}
	rs = append(rs, CheckResult{Check: "main", Duration: time.Hour, Reused: true}, CheckResult{Check: "main", Summary: "skipped: x"},
		CheckResult{Check: "deps", Duration: time.Second})
	got := LearnCheckTimings(rs)
	if m := got["main"]; m.Runs != 10 || m.Median != 6*time.Minute || m.P90 != 10*time.Minute {
		t.Fatalf("%+v", m)
	}
	if got["deps"].Runs != 1 {
		t.Fatalf("%+v", got["deps"])
	}
}
