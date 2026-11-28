package app

import (
	"context"
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/ports"
)

// An account held out of limits until a far reset gets no session, so only a
// check of its own can see that it was freed early (a reset, a bigger plan).
func TestLimitedAccountIsFreedWhenTheProviderReportsRoom(t *testing.T) {
	e := newEnv(t)
	e.account("fake-1")
	r := e.svc.Runtime()
	e.svc.markAccountLimited(e.ctx, e.p, "fake-1", e.clock.Now().Add(72*time.Hour))
	if e.p.Snapshot().Accounts["fake-1"].Available(e.clock.Now()) {
		t.Fatal("the account was just marked limited")
	}
	probes := 0
	reset := e.clock.Now().Add(5 * time.Hour).UTC()
	e.prov.Handle(func(_ context.Context, spec ports.SessionSpec, emit func(ports.ProviderEvent)) (ports.SessionResult, error) {
		probes++
		if spec.Role != "limit-check" || spec.MaxTurns != 1 {
			t.Errorf("a limit check is one tiny turn, got %+v", spec)
		}
		emit(ports.ProviderEvent{Kind: ports.PEUsage, Limits: &domain.Usage{FiveHourPct: 3, WeeklyPct: 10, FiveHourResets: reset, Source: "session"}})
		return ports.SessionResult{}, nil
	})
	// Heard from just now: not asked again yet.
	r.recheckLimited(e.ctx, e.p)
	r.waitRechecks()
	if probes != 0 {
		t.Fatalf("%d checks right after the limit was recorded", probes)
	}
	e.clock.Advance(limitedRecheck + time.Minute)
	r.recheckLimited(e.ctx, e.p)
	r.waitRechecks()
	acc := e.p.Snapshot().Accounts["fake-1"]
	if probes != 1 || !acc.Available(e.clock.Now()) || acc.Status != domain.AccountOK || acc.Usage.FiveHourPct != 3 {
		t.Fatalf("after the check (%d): status %s usage %+v", probes, acc.Status, acc.Usage)
	}
	// Available now: nothing more to check.
	e.clock.Advance(limitedRecheck + time.Minute)
	r.recheckLimited(e.ctx, e.p)
	r.waitRechecks()
	if probes != 1 {
		t.Fatalf("%d checks of an account that is available", probes)
	}
}

// A check that hits the limit again keeps the account out, and the next
// check waits its turn.
func TestLimitedAccountStaysOutWhenTheCheckHitsTheLimit(t *testing.T) {
	e := newEnv(t)
	e.account("fake-1")
	r := e.svc.Runtime()
	e.svc.markAccountLimited(e.ctx, e.p, "fake-1", e.clock.Now().Add(72*time.Hour))
	probes := 0
	e.prov.Handle(func(_ context.Context, _ ports.SessionSpec, emit func(ports.ProviderEvent)) (ports.SessionResult, error) {
		probes++
		emit(ports.ProviderEvent{Kind: ports.PELimit, IsError: true, Text: "limit reached"})
		return ports.SessionResult{Limited: true}, nil
	})
	e.clock.Advance(limitedRecheck + time.Minute)
	r.recheckLimited(e.ctx, e.p)
	r.waitRechecks()
	if probes != 1 || e.p.Snapshot().Accounts["fake-1"].Available(e.clock.Now()) {
		t.Fatalf("%d checks; the account must stay out", probes)
	}
	r.recheckLimited(e.ctx, e.p)
	r.waitRechecks()
	if probes != 1 {
		t.Fatalf("%d checks within %s", probes, limitedRecheck)
	}
}

// A provider that reports a window as 0% with no reset (a fresh plan) frees
// it: an empty figure is not "unknown" once a request went through.
func TestFreedUsageClearsFullWindowsTheProviderReportsEmpty(t *testing.T) {
	far := time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC)
	old := domain.Usage{FiveHourPct: 100, FiveHourResets: far, WeeklyPct: 99, WeeklyResets: far}
	u := freedUsage(old, &domain.Usage{FiveHourPct: 0, WeeklyPct: 0})
	if u.FiveHourPct != 0 || u.WeeklyPct != 0 {
		t.Fatalf("usage %+v", u)
	}
	a := domain.Account{ID: "a", Status: domain.AccountLimited, Usage: u}
	if !a.Available(far.Add(-time.Hour)) {
		t.Fatal("a freed account is available")
	}
	kept := freedUsage(domain.Usage{FiveHourPct: 100, FiveHourResets: far, WeeklyPct: 40, WeeklyResets: far}, &domain.Usage{FiveHourPct: 12, FiveHourResets: far})
	if kept.FiveHourPct != 12 || kept.WeeklyPct != 40 {
		t.Fatalf("a window the provider did not report keeps its figure: %+v", kept)
	}
}
