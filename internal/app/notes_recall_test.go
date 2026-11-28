package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// A recall says what is wrong with the question before it searches, and an
// empty memory says so instead of failing.
func TestRecallNotesRefusesWhatItCannotAnswer(t *testing.T) {
	e := newEnv(t)
	it := e.create(NewItem{Title: "Asks", Kind: "simple", Criteria: crit(ears), Priority: "P1"})
	e.mutate(it.ID, func(x *domain.Item) { x.Step, x.StepStartedAt = "implement", e.clock.Now().Add(-time.Minute) })
	a := agent("implementer", it.ID, "implement")
	if _, _, err := e.svc.RecallNotes(e.ctx, "nope", a, it.ID, "q", nil); err == nil {
		t.Fatal("an unknown project")
	}
	if _, _, err := e.svc.RecallNotes(e.ctx, "demo", a, "not an id", "q", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a bad item id: %v", err)
	}
	if _, _, err := e.svc.RecallNotes(e.ctx, "demo", a, "I-999", "q", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown item: %v", err)
	}
	if _, _, err := e.svc.RecallNotes(e.ctx, "demo", a, "", "  ", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nothing asked: %v", err)
	}
	text, ids, err := e.svc.RecallNotes(e.ctx, "demo", a, "", "anything about a.go", nil)
	if err != nil || len(ids) != 0 || !strings.HasPrefix(text, "No notes") && !strings.Contains(text, "no notes yet") {
		t.Fatalf("an empty memory: %q %v %v", text, ids, err)
	}
}

// Only a note id can be restored.
func TestRestoreNoteNeedsANoteID(t *testing.T) {
	e := newEnv(t)
	if err := e.svc.RestoreNote(e.ctx, "demo", owner(), "I-3"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an item id: %v", err)
	}
	if err := e.svc.RestoreNote(e.ctx, "nope", owner(), "M-1"); err == nil {
		t.Fatal("an unknown project")
	}
}

// The runtime reports the standby of each project and whether it drains.
func TestRuntimeReportsStandbyAndDraining(t *testing.T) {
	e := newEnv(t)
	r := e.svc.Runtime()
	r.SetProjectStandby(map[string]string{"demo": "owner"})
	if got := r.ProjectStandby(); got["demo"] != "owner" || len(got) != 1 {
		t.Fatalf("standby %v", got)
	}
	got := r.ProjectStandby()
	got["other"] = "x"
	if _, leaked := r.ProjectStandby()["other"]; leaked {
		t.Fatal("the map given out is a copy")
	}
	r.SetProjectStandby(nil)
	if r.Draining() {
		t.Fatal("not draining at start")
	}
	r.SetDraining(true)
	if !r.Draining() {
		t.Fatal("draining once set")
	}
	r.SetDraining(false)
}

func TestHasStepEvent(t *testing.T) {
	it := &domain.Item{Step: "review", Runs: map[string]domain.StepRun{"implement": {}}}
	if !hasStepEvent(it, "implement") || hasStepEvent(it, "review") || hasStepEvent(it, "plan") {
		t.Fatal("a step has a recorded run once the item moved past it")
	}
}
