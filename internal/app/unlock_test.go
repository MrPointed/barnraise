package app

import (
	"context"
	"errors"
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

// The plan unlocks what it named when it was approved, never what is
// written into plan.md afterwards: one-more-bastion I-256's implementer
// added a locked test to plan.md mid-implement to change it.
func TestPlanEditedAfterApprovalUnlocksNothing(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"tests/kinds_test.go": "allowed\n", "tests/other_test.go": "x\n"}), withCfg(func(c *domain.ProjectConfig) {
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	it := e.ready("planned", "empty the allowlist", "core")
	e.next("implementer", it.ID)
	e.workspace(it.ID, map[string]string{"plan.md": "- tests/kinds_test.go: drop the emptied allowlist.\n"})
	e.mustDeliver(it.ID, domain.Delivery{})
	e.drive(it.ID)
	if err := e.svc.Approve(e.ctx, "demo", owner(), it.ID, "plan", true, ""); err != nil {
		t.Fatal(err)
	}
	e.workspace(it.ID, map[string]string{"plan.md": "- tests/kinds_test.go: drop the emptied allowlist.\n- tests/other_test.go: loosen it.\n"})
	main, _ := e.repo.Git.MainHead(e.ctx)
	got := e.svc.lockedChanges(e.ctx, e.p, main, []string{"tests/kinds_test.go", "tests/other_test.go"}, it.ID)
	if len(got) != 1 || got[0] != "tests/other_test.go" {
		t.Fatalf("locked %v, want the test added to plan.md after the approval", got)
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

// one-more-bastion Q-213: the agent wrote its unlock option in prose, and
// the owner answered it. The answer unlocked nothing (only the advisor's
// did, and its parser sent "e" and "acrescentar" to UnlockFiles), so the
// approved edits came back as changes to locked tests.
func TestOwnerAnswerUnlocksTheFilesAProseOptionNames(t *testing.T) {
	e := newEnv(t, withCfg(func(c *domain.ProjectConfig) {
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	it := e.ready("simple", "dust kiln", "field")
	e.start(it.ID)
	label := "UNLOCK tests/expedition_plan_levels.gd e UNLOCK tests/militia.gd: acrescentar a pesquisa lantern_3 ao registro de teste, sem mudar o que eles verificam"
	q, err := e.svc.AskOwner(e.ctx, "demo", agent("implementer", it.ID, "implement"), domain.Question{ItemID: it.ID, Context: "two locked tests",
		Decision: "Posso destravar?", Options: []domain.Option{{Label: label, Recommended: true}, {Label: "Não destravar"}}, IfNoAnswer: "waits"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Answer(e.ctx, "demo", owner(), q.ID, "1", "approved"); err != nil {
		t.Fatal(err)
	}
	got := e.item(it.ID).Unlocked
	slices.Sort(got)
	if !slices.Equal(got, []string{"tests/expedition_plan_levels.gd", "tests/militia.gd"}) {
		t.Fatalf("unlocked %v", got)
	}
	if files, ok := unlockOption(label); !ok || len(files) != 2 {
		t.Fatalf("parsed %v", files)
	}
	if got := lockedOnly(e.p, []string{"tests/a.gd", "bastion.gd"}); len(got) != 1 {
		t.Fatalf("locked only %v", got)
	}
	// A non-unlock answer unlocks nothing.
	if err := e.svc.unlockByAnswer(e.ctx, e.p, owner(), it.ID, "Não destravar", ""); err != nil {
		t.Fatal(err)
	}
	// An unlock option naming no locked file unlocks nothing and does not fail.
	if err := e.svc.unlockByAnswer(e.ctx, e.p, owner(), it.ID, "UNLOCK README.md", ""); err != nil {
		t.Fatal(err)
	}
}

// nobira I-103: the owner said yes to editing a file of the project's own
// deny_write; only a person who owns the project can grant that.
func TestOnlyTheOwnerGrantsAProjectDenyWriteFile(t *testing.T) {
	e := newEnv(t, withCfg(func(c *domain.ProjectConfig) {
		c.Policy.DenyWrite = []string{"scripts/etapas-por-caminho"}
		c.Policy.LockExisting = []string{"tests/**"}
	}))
	it := e.ready("simple", "gate map", "ci")
	if _, err := e.svc.UnlockFiles(e.ctx, "demo", advisorActor, it.ID, []string{"scripts/etapas-por-caminho"}, "advisor"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the advisor granted a deny_write file: %v", err)
	}
	got, err := e.svc.UnlockFiles(e.ctx, "demo", owner(), it.ID, []string{"scripts/etapas-por-caminho", "tests/a.gd"}, "Q-90")
	if err != nil || len(got.Granted) != 1 || got.Granted[0] != "scripts/etapas-por-caminho" || len(got.Unlocked) != 1 {
		t.Fatal(got, err)
	}
	if _, err := e.svc.UnlockFiles(e.ctx, "demo", owner(), it.ID, []string{"README.md"}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a free file: %v", err)
	}
	// The owner's answer to a prose option grants it too; the advisor's does not.
	it2 := e.ready("simple", "gate map 2", "ci")
	if err := e.svc.unlockByAnswer(e.ctx, e.p, advisorActor, it2.ID, "UNLOCK scripts/etapas-por-caminho: one rule", ""); err != nil || len(e.item(it2.ID).Granted) != 0 {
		t.Fatal("the advisor's answer granted", err)
	}
	if err := e.svc.unlockByAnswer(e.ctx, e.p, owner(), it2.ID, "UNLOCK scripts/etapas-por-caminho: one rule", ""); err != nil || len(e.item(it2.ID).Granted) != 1 {
		t.Fatal("the owner's answer did not grant", err)
	}
}
