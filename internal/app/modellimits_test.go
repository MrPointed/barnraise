package app

import (
	"strings"
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
)

type readyAdvisor struct {
	fakeAdvisor
	ready bool
}

func (r *readyAdvisor) Ready() (bool, string) { return r.ready, "" }

// The advisor gets the accounts that may run its model here, the least
// loaded first, and a limit it meets is recorded for the model or the account.
func TestAdvisorAccountsAndLimits(t *testing.T) {
	e := newEnv(t)
	e.account("a1")
	e.account("a2")
	got := e.svc.AdvisorAccounts("demo", "fake", "fable")
	if len(got) != 2 {
		t.Fatalf("two accounts may run it: %+v", got)
	}
	if e.svc.AdvisorAccounts("nope", "fake", "fable") != nil {
		t.Fatal("an unknown project has none")
	}
	resets := e.clock.Now().Add(time.Hour)
	e.svc.AdvisorLimit("demo", "a1", "fable", resets, true)
	if !e.svc.modelLimited("a1", "fable", e.clock.Now()) {
		t.Fatal("the model alone is limited on a1")
	}
	if got := e.svc.AdvisorAccounts("demo", "fake", "fable"); len(got) != 1 || got[0].ID != "a2" {
		t.Fatalf("a1 cannot run that model now: %+v", got)
	}
	e.svc.AdvisorLimit("demo", "a2", "fable", resets, false)
	e.svc.AdvisorLimit("nope", "a2", "fable", resets, false) // an unknown project records nothing
	if got := e.svc.AdvisorAccounts("demo", "fake", "fable"); len(got) != 0 {
		t.Fatalf("a2's window is spent: %+v", got)
	}
}

// The advisor's status says why it cannot answer, and until when.
func TestAdvisorStatus(t *testing.T) {
	e := newEnv(t)
	if e.svc.AdvisorStatus("nope") != "" {
		t.Fatal("an unknown project")
	}
	set := func(a Advisor) {
		pp := *e.p.Ports()
		pp.Advisor = a
		e.p.portsV.Store(&pp)
	}
	set(nil)
	if s := e.svc.AdvisorStatus("demo"); s == "" {
		t.Fatal("no advisor says so")
	}
	set(&fakeAdvisor{})
	if s := e.svc.AdvisorStatus("demo"); s != "" {
		t.Fatalf("an advisor that cannot tell is taken as ready: %q", s)
	}
	r := &readyAdvisor{ready: true}
	set(r)
	if s := e.svc.AdvisorStatus("demo"); s != "" {
		t.Fatalf("ready: %q", s)
	}
	r.ready = false
	limited := e.svc.AdvisorStatus("demo")
	if limited == "" {
		t.Fatal("not ready says so")
	}
	e.account("a1")
	e.svc.markAccountLimited(e.ctx, e.p, "a1", e.clock.Now().Add(2*time.Hour))
	until := e.svc.AdvisorStatus("demo")
	if until == "" || until == limited || !strings.Contains(until, ":") {
		t.Fatalf("with a known reset it says until when: %q (without: %q)", until, limited)
	}
}

// The provider advisor is ready while one model of its ladder has an account.
func TestProviderAdvisorReady(t *testing.T) {
	none := &ProviderAdvisor{Model: "fable"}
	if ok, why := none.Ready(); ok || why == "" {
		t.Fatal("no account: not ready")
	}
	one := &ProviderAdvisor{Model: "fable", Account: func() (domain.Account, bool) { return domain.Account{ID: "a"}, true }}
	if ok, _ := one.Ready(); !ok {
		t.Fatal("one account: ready")
	}
	spent := &ProviderAdvisor{Model: "fable", Account: func() (domain.Account, bool) { return domain.Account{}, false }}
	if ok, _ := spent.Ready(); ok {
		t.Fatal("the one account cannot run now")
	}
	ladder := &ProviderAdvisor{Models: []string{"big", "small"}, Accounts: func(m string) []domain.Account {
		if m == "small" {
			return []domain.Account{{ID: "a"}}
		}
		return nil
	}}
	if ok, _ := ladder.Ready(); !ok {
		t.Fatal("the next model of the ladder has an account")
	}
}
