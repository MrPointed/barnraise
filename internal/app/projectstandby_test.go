package app

import (
	"errors"
	"testing"
)

// A project in standby on this machine starts no work here; the machine's
// other projects, and the project once out of standby, do.
func TestAProjectInStandbyOnThisMachineStartsNothingHere(t *testing.T) {
	e := newEnv(t)
	it := e.create(NewItem{Title: "Some work", Kind: "simple", Criteria: crit(ears), Priority: "P1"})
	r := e.svc.Runtime()
	r.SetProjectStandby(map[string]string{"demo": "the app runs on the other machine"})
	if on, why := r.StandbyIn("demo"); !on || why == "" {
		t.Fatalf("standby in demo: %v %q", on, why)
	}
	if on, _ := r.StandbyIn("other"); on {
		t.Fatal("another project is not in standby")
	}
	if _, err := e.svc.NextWork(e.ctx, "demo", slot("implementer")); !errors.Is(err, ErrStandby) {
		t.Fatalf("a project in standby gave work: %v", err)
	}
	if on, _ := r.Standby(); on {
		t.Fatal("the machine itself is not in standby")
	}
	r.SetProjectStandby(nil)
	e.next("implementer", it.ID)
}
