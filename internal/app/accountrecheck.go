package app

import (
	"context"
	"os"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/ports"
)

// limitedRecheck is how often a machine asks the provider again about an
// account it holds as out of limits. A limited account gets no session, and
// sessions are what keep its usage current, so without this it would stay
// out until the reset it was told, even after an early reset or a bigger
// plan freed it.
const limitedRecheck = 20 * time.Minute

// probeModels is the cheapest model to ask with, per provider; a provider
// not listed is asked with its CLI's default.
var probeModels = map[string]string{"claude": "haiku"}

// recheckLimited asks the provider, in the background, about every account
// this machine runs that is out of limits and has not been heard from for
// limitedRecheck.
func (r *Runtime) recheckLimited(ctx context.Context, p *Project) {
	s := r.s
	now := s.d.Clock.Now()
	for _, a := range p.Snapshot().AccountList() {
		if a.Status == domain.AccountExpired || a.Status == domain.AccountOff || a.Available(now) || !a.UsableOn(s.d.Machine) {
			continue
		}
		if now.Sub(a.Usage.UpdatedAt) < limitedRecheck {
			continue
		}
		key := p.Name + "/" + a.ID
		r.mu.Lock()
		last, busy := r.lastRecheck[key], r.rechecking[key]
		due := !busy && now.Sub(last) >= limitedRecheck
		if due {
			r.lastRecheck[key], r.rechecking[key] = now, true
		}
		r.mu.Unlock()
		if !due {
			continue
		}
		acc := *a.On(s.d.Machine, s.d.DataDir)
		r.rechecks.Add(1)
		go func() {
			defer r.rechecks.Done()
			defer func() {
				r.mu.Lock()
				delete(r.rechecking, key)
				r.mu.Unlock()
			}()
			r.probeAccount(context.WithoutCancel(ctx), p, acc)
		}()
	}
}

// waitRechecks waits for the limit checks under way (tests).
func (r *Runtime) waitRechecks() { r.rechecks.Wait() }

// probeAccount sends one tiny request on the account and records what the
// provider says of its windows. An answer without a limit frees the account.
func (r *Runtime) probeAccount(ctx context.Context, p *Project, acc domain.Account) {
	s := r.s
	prov, _, endpoint, ok := s.providerFor(p.Cfg(), acc.Provider)
	if !ok || prov == nil || endpoint != nil {
		return // key-based endpoints have no subscription windows
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	sess, err := prov.Open(ctx, ports.SessionSpec{Agent: "limit-check-" + acc.ID, Role: "limit-check", Account: acc,
		Model: probeModels[acc.Provider], Workdir: os.TempDir(), Prompt: "Reply with the single word OK.",
		MaxTurns: 1, Timeout: 2 * time.Minute, RunAsUser: acc.LinuxUser})
	if err != nil {
		s.d.Log.Debug("limit check", "account", acc.ID, "err", err)
		return
	}
	var limits *domain.Usage
	limited := false
	var resets time.Time
	for ev := range sess.Events() {
		switch ev.Kind {
		case ports.PEUsage:
			if ev.Limits != nil {
				u := *ev.Limits
				limits = &u
			}
		case ports.PELimit:
			limited = true
			if !ev.ResetsAt.IsZero() {
				resets = ev.ResetsAt
			}
		}
	}
	res, err := sess.Wait()
	if res.Limited {
		limited = true
		if !res.ResetsAt.IsZero() {
			resets = res.ResetsAt
		}
	}
	switch {
	case limited:
		s.d.Log.Info("limit check: still out of limits", "account", acc.ID, "resets", resets)
		s.markAccountLimited(ctx, p, acc.ID, resets)
	case limits != nil || err == nil:
		cur := p.Snapshot().Accounts[acc.ID]
		if cur == nil {
			return
		}
		u := freedUsage(cur.Usage, limits)
		u.UpdatedAt = s.d.Clock.Now().UTC()
		s.d.Log.Info("limit check: the account answers again", "account", acc.ID,
			"five_hour", u.FiveHourPct, "weekly", u.WeeklyPct)
		if err := s.ReportUsage(ctx, p.Name, System(), acc.ID, u); err != nil {
			s.d.Log.Debug("limit check", "account", acc.ID, "err", err)
		}
	default:
		s.d.Log.Debug("limit check", "account", acc.ID, "err", err)
	}
}

// freedUsage is the account's usage after a request went through without a
// limit: the windows the provider reported, and for a window it did not
// report, the old figure, unless that figure was full (the request just
// proved there is room).
func freedUsage(old domain.Usage, reported *domain.Usage) domain.Usage {
	u := old
	u.Source = "limit-check"
	if reported != nil {
		r := *reported
		if r.FiveHourPct > 0 || !r.FiveHourResets.IsZero() {
			u.FiveHourPct, u.FiveHourResets = r.FiveHourPct, r.FiveHourResets
		} else if u.FiveHourPct >= 100 {
			u.FiveHourPct, u.FiveHourResets = 0, time.Time{}
		}
		if r.WeeklyPct > 0 || !r.WeeklyResets.IsZero() {
			u.WeeklyPct, u.WeeklyResets = r.WeeklyPct, r.WeeklyResets
		}
		if r.WeeklyTopPct > 0 {
			u.WeeklyTopPct = r.WeeklyTopPct
		}
	}
	if u.FiveHourPct >= 100 {
		u.FiveHourPct, u.FiveHourResets = 0, time.Time{}
	}
	if u.WeeklyPct >= 99 && (reported == nil || (reported.WeeklyPct == 0 && reported.WeeklyResets.IsZero())) {
		u.WeeklyPct, u.WeeklyResets = 0, time.Time{}
	}
	return u
}
