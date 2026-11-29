package app

import (
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/testkit"
)

// Part 2 of a split piece of work may change the locked test part 1
// created (one-more-bastion I-138 and I-137's "the Blug has no kind yet");
// a test older than the chain stays locked.
func TestDependentItemMayChangeTheTestItsDependencyCreated(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"tests/old_test.go": "old\n"}), withCfg(func(c *domain.ProjectConfig) {
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	part1 := e.ready("simple", "part 1", "x")
	e.repo.PushToMain(t, "feat: part 1\n\n"+domain.CommitTrailer(part1.ID), map[string]string{"tests/blug_test.go": "no kind yet\n"})
	e.mutate(part1.ID, func(it *domain.Item) {
		it.Status, it.FilesTouched = domain.StatusIntegrated, []string{"tests/blug_test.go"}
	})
	if err := e.repo.Git.Fetch(e.ctx); err != nil {
		t.Fatal(err)
	}
	testkit.RunGit(t, e.root, "merge", "-q", "--ff-only", "origin/main")
	part2 := e.create(NewItem{Title: "part 2", Kind: "simple", Area: "x", Criteria: crit(ears), Deps: []string{part1.ID}})
	main, _ := e.repo.Git.MainHead(e.ctx)
	got := e.svc.lockedChanges(e.ctx, e.p, main, []string{"tests/blug_test.go", "tests/old_test.go"}, part2.ID)
	if len(got) != 1 || got[0] != "tests/old_test.go" {
		t.Fatalf("locked %v, want only the older test", got)
	}
}

// The approved plan names the existing tests it changes and how: those are
// unlocked for the item, and only those (one-more-bastion I-139 asked the
// owner a second time for edits Q-176 had already approved in its plan).
func TestApprovedPlanUnlocksTheLockedFilesItNames(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"tests/curve_test.go": "17\n", "tests/other_test.go": "x\n"}), withCfg(func(c *domain.ProjectConfig) {
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	it := e.ready("simple", "blug in the hordes", "x")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"plan.md": "## Locked tests\n- tests/curve_test.go: the imp count leaves out the Blugs.\n"})
	e.svc.unlockPlannedFiles(e.ctx, e.p, e.item(it.ID))
	got := e.item(it.ID).Unlocked
	if len(got) != 1 || got[0] != "tests/curve_test.go" {
		t.Fatalf("unlocked %v, want only the test the plan names", got)
	}
}
