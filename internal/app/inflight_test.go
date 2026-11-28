package app

import "testing"

func TestWorkInFlightCountsChecksAndTheQueue(t *testing.T) {
	e := newEnv(t)
	if n := e.svc.WorkInFlight(); n != 0 {
		t.Fatalf("idle: %d", n)
	}
	e.p.mu.Lock()
	e.p.running["I-1"] = "driver"
	e.p.mu.Unlock()
	e.p.queueSince.Store(1)
	if n := e.svc.WorkInFlight(); n != 2 {
		t.Fatalf("a check and a queue pass: %d", n)
	}
}
