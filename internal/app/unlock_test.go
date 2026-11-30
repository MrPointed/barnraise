package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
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

// An agent's close_item call ends as soon as it is answered: the cleanup of
// the closed item's checkout still runs to the end (one-more-bastion I-162's
// git worktree prune was cancelled halfway).
func TestClosingAnItemCleansUpPastTheRequest(t *testing.T) {
	e := newEnv(t, withGit())
	it := e.ready("simple", "obsolete draft", "x")
	dir := e.svc.WorktreeDir("demo", "_refine-"+it.ID)
	if err := e.repo.Git.AddDetachedWorktree(e.ctx, dir, "HEAD"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, err := e.svc.CloseItem(ctx, "demo", owner(), it.ID, "obsolete", "", ""); err != nil {
		t.Fatal(err)
	}
	if pathExists(dir) {
		t.Fatal("the refine checkout of a closed item stayed")
	}
	if list := testkit.RunGit(t, e.root, "worktree", "list", "--porcelain"); strings.Contains(list, "_refine-"+it.ID) {
		t.Fatalf("git still lists the closed item's checkout:\n%s", list)
	}
}

// Through the real approval of a plan (it ends as "approve", not "pass"),
// the locked file the plan names is unlocked: one-more-bastion I-186's plan
// named tests/architecture_kinds.gd, was approved, and its delivery was sent
// back for changing that test anyway.
func TestPlanApprovalUnlocksWhatThePlanNames(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"tests/kinds_test.go": "allowed\n"}), withCfg(func(c *domain.ProjectConfig) {
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	it := e.ready("planned", "empty the allowlist", "core")
	e.next("implementer", it.ID)
	e.workspace(it.ID, map[string]string{"plan.md": "## Locked tests\n- tests/kinds_test.go: drop the emptied allowlist.\n"})
	e.mustDeliver(it.ID, domain.Delivery{})
	e.drive(it.ID)
	if err := e.svc.Approve(e.ctx, "demo", owner(), it.ID, "plan", true, ""); err != nil {
		t.Fatal(err)
	}
	if got := e.item(it.ID).Unlocked; len(got) != 1 || got[0] != "tests/kinds_test.go" {
		t.Fatalf("unlocked %v after the plan was approved", got)
	}
}

// An item already past its plan's approval (one-more-bastion I-186, approved
// before the unlock fired on "approve") is not refused for the locked file
// its plan names; one its plan does not name stays locked.
func TestPastPlanApprovalThePlannedLockedFileIsOpen(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"tests/kinds_test.go": "allowed\n", "tests/other_test.go": "x\n"}), withCfg(func(c *domain.ProjectConfig) {
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	it := e.ready("planned", "empty the allowlist", "core")
	e.next("implementer", it.ID)
	e.workspace(it.ID, map[string]string{"plan.md": "- tests/kinds_test.go: drop the emptied allowlist.\n"})
	e.mutate(it.ID, func(x *domain.Item) { x.Step, x.Unlocked = "implement", nil })
	main, _ := e.repo.Git.MainHead(e.ctx)
	got := e.svc.lockedChanges(e.ctx, e.p, main, []string{"tests/kinds_test.go", "tests/other_test.go"}, it.ID)
	if len(got) != 1 || got[0] != "tests/other_test.go" {
		t.Fatalf("locked %v, want only the test the plan does not name", got)
	}
}

// The runner's hooks: main's commit for sharing runs on main, and the
// folders whose logs a failing check may quote.
func TestCheckRunnerHooks(t *testing.T) {
	e := newEnv(t, withGit())
	main, _ := e.repo.Git.MainHead(e.ctx)
	if got := e.svc.MainHeadOf(e.ctx, "demo"); got == "" || got != main {
		t.Fatalf("MainHeadOf = %q, want %q", got, main)
	}
	if e.svc.MainHeadOf(e.ctx, "nope") != "" {
		t.Fatal("an unknown project has a main")
	}
	roots := e.svc.checkLogRoots(e.p, domain.CheckDef{Writable: []string{"state/logs", " ", "/abs/out"}}, "/wt/I-1")
	want := []string{"/wt/I-1", filepath.Join(e.p.Cfg().Root, "state/logs"), "/abs/out"}
	if !slices.Equal(roots, want) {
		t.Fatalf("roots %v, want %v", roots, want)
	}
}
