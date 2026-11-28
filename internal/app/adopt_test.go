package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/testkit"
)

// pushForeign pushes another cluster's item I-50, committed at when, and
// claims it for machine apolo.
func pushForeign(t *testing.T, e *env, when time.Time) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	testkit.RunGit(t, filepath.Dir(other), "clone", "-q", e.repo.Remote, other)
	testkit.RunGit(t, other, "checkout", "-qb", "br/I-50-their-work")
	testkit.WriteFile(t, other, "a.go", "theirs\n")
	testkit.WriteFile(t, other, "plan.md", "# Plan for I-50\n\n1. Rework a.go.\n")
	t.Setenv("GIT_COMMITTER_DATE", when.Format(time.RFC3339))
	t.Setenv("GIT_AUTHOR_DATE", when.Format(time.RFC3339))
	testkit.RunGit(t, other, "add", "-A")
	testkit.RunGit(t, other, "commit", "-qm", "their work")
	testkit.RunGit(t, other, "push", "-q", "origin", "br/I-50-their-work")
	if _, err := e.arb.Claim(e.ctx, "claims/I-50", "apolo"); err != nil {
		t.Fatal(err)
	}
}

// Another cluster's item whose machine still renews its claim but whose
// branch stopped moving counts as stale, and adopting it continues it here
// on its branch, once: the handover names the new item.
func TestAdoptingAnIdleItemOfAnotherCluster(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.go": "a\n"}))
	pushForeign(t, e, e.clock.Now())
	e.svc.refreshForeignWork(e.ctx, e.p, e.clock.Now().Add(foreignEvery))
	if _, err := e.svc.Adopt(e.ctx, "demo", owner(), "I-50", AdoptOptions{}); err == nil || !strings.Contains(err.Error(), "still moving") {
		t.Fatalf("an item that moves is adopted only with --force, got %v", err)
	}
	// Half a day without a commit while apolo keeps renewing the claim.
	e.clock.Advance(foreignIdleAfter + time.Hour)
	if _, err := e.arb.Claim(e.ctx, "claims/I-50", "apolo"); err == nil {
		t.Fatal("the claim is still held")
	}
	it, err := e.svc.Adopt(e.ctx, "demo", owner(), "I-50", AdoptOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if it.Branch != "br/I-50-their-work" || !strings.Contains(it.Body, "Rework a.go") || !strings.Contains(it.Body, "apolo") {
		t.Fatalf("adopted item: branch %q body %q", it.Branch, it.Body)
	}
	info, err := e.arb.Inspect(e.ctx, handoverKey("I-50"))
	if err != nil || !info.Held || info.Holder != "m1 "+it.ID {
		t.Fatalf("handover %+v %v", info, err)
	}
	if _, err := e.svc.Adopt(e.ctx, "demo", owner(), "I-50", AdoptOptions{Force: true}); err == nil {
		t.Fatal("an item is adopted once")
	}
	e.svc.refreshForeignWork(e.ctx, e.p, e.clock.Now().Add(2*foreignEvery))
	if got := e.svc.ForeignWork("demo"); len(got) != 0 {
		t.Fatalf("an adopted item is no one else's work: %v", got)
	}
}

// The cluster whose item was adopted stops it and closes it as done by the
// adopting cluster's item.
func TestAnAdoptedItemIsClosedByItsCluster(t *testing.T) {
	e := newEnv(t)
	it := e.create(NewItem{Title: "Their subject", Kind: "simple", Criteria: crit(ears), Priority: "P1"})
	e.svc.holdHousekeeping(e.ctx, e.p)
	e.svc.yieldAdopted(e.ctx, e.p, e.clock.Now())
	if e.item(it.ID).Status.Terminal() {
		t.Fatal("closed without a handover")
	}
	if _, err := e.arb.Claim(e.ctx, handoverKey(it.ID), "apolo I-121"); err != nil {
		t.Fatal(err)
	}
	e.svc.yieldAdopted(e.ctx, e.p, e.clock.Now().Add(handoverEvery))
	got := e.item(it.ID)
	if got.Status != domain.StatusClosed || got.ClosedReason != "done_by" || got.ClosedBy != "I-121" {
		t.Fatalf("status %s reason %s by %s", got.Status, got.ClosedReason, got.ClosedBy)
	}
}
