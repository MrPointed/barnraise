package app

import (
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// An item whose criteria ask for screenshots, in a project whose sessions
// take them on a virtual display, goes only to a machine that has one; the
// others take the rest of the queue.
func TestItemsThatAskForCapturesGoToAMachineWithADisplay(t *testing.T) {
	e := newEnv(t, withCfg(func(c *domain.ProjectConfig) { c.Policy.VirtualDisplay = true }))
	shots := e.create(NewItem{Title: "Fit the icons", Kind: "simple", Priority: "P0",
		Criteria: []domain.Criterion{{Text: "WHEN the page is captured, THE SYSTEM SHALL show the icons inside their rows", Check: "before/after screenshots from scripts/shot.sh"}}})
	plain := e.create(NewItem{Title: "Tidy a helper", Kind: "simple", Priority: "P1", Criteria: crit(ears)})
	bare := slot("implementer")
	a, err := e.svc.NextWork(e.ctx, "demo", bare)
	if err != nil || a.Item.ID != plain.ID {
		t.Fatalf("a machine without Xvfb got %v (%v), want %s", a, err, plain.ID)
	}
	withX := slot("implementer")
	withX.Agent = "implementer-m1-2"
	withX.Machine.Labels = append(withX.Machine.Labels, DisplayLabel)
	if a, err = e.svc.NextWork(e.ctx, "demo", withX); err != nil || a.Item.ID != shots.ID {
		t.Fatalf("the machine with Xvfb got %v (%v), want %s", a, err, shots.ID)
	}
	// Without the policy, captures are not this machine's business.
	cfg := domain.ProjectConfig{}
	if !itemFits(&cfg, e.item(shots.ID), "implementer", bare.Machine) {
		t.Fatal("without policy.virtual_display any machine fits")
	}
	if !itemFits(e.cfg, e.item(shots.ID), "reviewer", bare.Machine) {
		t.Fatal("a review needs no display")
	}
}

// An item held at its implement step by a machine without a display goes
// back to the queue when another machine of the cluster has one.
func TestAMachineWithoutADisplayGivesBackAnItemThatNeedsOne(t *testing.T) {
	e := newEnv(t, withCfg(func(c *domain.ProjectConfig) { c.Policy.VirtualDisplay = true }))
	it := e.create(NewItem{Title: "Fit the icons", Kind: "simple", Priority: "P0",
		Criteria: []domain.Criterion{{Text: "WHEN the page is shown, THE SYSTEM SHALL fit the icons", Check: "screenshots attached to the item"}}})
	withX := slot("implementer")
	withX.Machine.Labels = append(withX.Machine.Labels, DisplayLabel)
	a, err := e.svc.NextWork(e.ctx, "demo", withX)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.doneRunning(e.p, a.Item.ID, withX.Agent) // between two steps
	here := domain.Machine{Name: "m1"}
	other := domain.Machine{Name: "m2", Labels: []string{DisplayLabel}, LastSeen: e.clock.Now()}
	// Alone, it keeps the item: nowhere else could take it.
	e.svc.releaseMisplaced(e.ctx, e.p, here, []domain.Machine{here})
	if got := e.item(it.ID); got.Claim == nil {
		t.Fatal("given back with no machine that can take it")
	}
	e.svc.releaseMisplaced(e.ctx, e.p, here, []domain.Machine{here, other})
	got := e.item(it.ID)
	if got.Claim != nil || got.Status != domain.StatusReady {
		t.Fatalf("status %s claim %+v", got.Status, got.Claim)
	}
}
