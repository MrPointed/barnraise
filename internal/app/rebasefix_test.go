package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/testkit"
)

// sendBackForConflict records the rework round the merge queue writes when
// the item does not rebase on main.
func (e *env) sendBackForConflict(id string) {
	e.t.Helper()
	if _, err := e.svc.mutateItem(e.ctx, e.p, id, domain.EvItemUpdated, "test", func(it *domain.Item) error {
		it.Rework = append(it.Rework, domain.ReworkRecord{From: "integrate", To: "implement", By: "merge-queue",
			Reason: "merge queue: rebase on main conflicts: rebase conflict: a.txt", Outcome: "fail"})
		return nil
	}, domain.Payload{}); err != nil {
		e.t.Fatal(err)
	}
}

// The merge queue sent the item back for a conflict. Barnraise rebases the
// branch itself and stops at the file the agent must resolve; .barnraise/
// takes main's side. The agent only edits the file, and the step's commit
// finishes the rebase, without the empty files the sandbox mounts.
func TestBarnraiseRebasesForTheAgent(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.txt": "one\ntwo\nthree\n", ".barnraise/map.md": "map 0\n"}))
	it := e.ready("simple", "conflicting", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"a.txt": "one\nTWO from item\nthree\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	main := e.repo.PushToMain(t, "main edit", map[string]string{"a.txt": "one\nTWO from main\nthree\n", ".barnraise/map.md": "map 1\n"})
	e.sendBackForConflict(it.ID)

	left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir)
	if !slices.Equal(left, []string{"a.txt"}) {
		t.Fatalf("stopped at %v, want a.txt", left)
	}
	if b := rebaseBrief(left); !strings.Contains(b, "a.txt") || !strings.Contains(b, "Do not run git rebase") {
		t.Fatalf("brief %q", b)
	}
	// A safety commit while the session works leaves the rebase alone.
	if e.svc.settleUnfinished(e.ctx, e.p, it.ID, dir, true) {
		t.Fatal("a live session's rebase was settled")
	}
	testkit.WriteFile(t, dir, "a.txt", "one\nTWO from main and from item\nthree\n")
	for _, f := range []string{".bashrc", ".mcp.json", ".claude/agents"} {
		testkit.WriteFile(t, dir, f, "")
		if err := os.Chmod(filepath.Join(dir, f), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "chore: done step implement"); err != nil {
		t.Fatal(err)
	}
	if base := testkit.RunGit(t, dir, "merge-base", "HEAD", main); base != main {
		t.Fatal("the branch is not on main")
	}
	if st := testkit.RunGit(t, dir, "status", "--porcelain"); st != "" {
		t.Fatalf("worktree dirty: %q", st)
	}
	tracked := testkit.RunGit(t, dir, "ls-files")
	for _, f := range []string{".bashrc", ".mcp.json", ".claude/agents"} {
		if strings.Contains(tracked, f) || exists(filepath.Join(dir, f)) {
			t.Fatalf("%s rode with the commit or stayed behind", f)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".barnraise/map.md")); string(got) != "map 1\n" {
		t.Fatalf(".barnraise/map.md = %q, want main's", got)
	}
	// Already on main: the next session has nothing to rebase.
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir); len(left) != 0 {
		t.Fatalf("rebased again: %v", left)
	}
}

// A rebase the agent left unresolved is undone before the step's commit:
// the branch stays as it was, and no conflict marker lands on it.
func TestUnresolvedRebaseIsUndoneBeforeTheCommit(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.txt": "one\ntwo\nthree\n"}))
	it := e.ready("simple", "left halfway", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"a.txt": "one\nTWO from item\nthree\n"})
	before, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work")
	if err != nil {
		t.Fatal(err)
	}
	e.repo.PushToMain(t, "main edit", map[string]string{"a.txt": "one\nTWO from main\nthree\n"})
	e.sendBackForConflict(it.ID)
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir); len(left) != 1 {
		t.Fatalf("stopped at %v", left)
	}
	// Another step is not the one sent back: nothing is prepared for it.
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "review", dir); len(left) != 1 {
		t.Fatalf("the stopped rebase is still reported: %v", left)
	}
	sha, err := e.svc.commitStep(e.ctx, e.p, it.ID, "chore: blocked step implement")
	if err != nil {
		t.Fatal(err)
	}
	if sha != before {
		t.Fatalf("head %s, want the branch as it was (%s)", sha, before)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); strings.Contains(string(got), "<<<<<<<") {
		t.Fatal("conflict markers left in the worktree")
	}
}

// A .barnraise/ file left changed in the worktree (Barnraise's own copy,
// which no agent writes) does not stop the queue's rebase: it refused with
// "local changes would be overwritten" and the item went back to its agent.
func TestRebaseIgnoresBarnraiseFilesLeftInTheWorktree(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.txt": "one\n", ".barnraise/map.md": "map 0\n"}))
	it := e.ready("simple", "map left behind", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"b.txt": "item\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	main := e.repo.PushToMain(t, "main edit", map[string]string{".barnraise/map.md": "map 1\n"})
	testkit.RunGit(t, dir, "fetch", "-q", "origin")
	testkit.WriteFile(t, dir, ".barnraise/map.md", "stale map\n")
	if _, err := e.svc.rebaseItem(e.ctx, e.p, e.item(it.ID), dir, main); err != nil {
		t.Fatalf("rebase refused: %v", err)
	}
	if base := testkit.RunGit(t, dir, "merge-base", "HEAD", main); base != main {
		t.Fatal("the branch is not on main")
	}
}

// verify called while the rebase Barnraise stopped for the agent still has
// conflicts says so and undoes nothing: the commit it makes first used to
// abort the rebase and throw away what the agent had resolved. Once the
// conflicts are resolved, verify finishes the rebase and runs the checks.
func TestVerifyDuringAStoppedRebaseKeepsTheResolution(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg), withFiles(map[string]string{"a.txt": "one\ntwo\nthree\n", "b.txt": "b\n"}))
	it := e.ready("simple", "verify mid rebase", "web")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"a.txt": "one\nTWO from item\nthree\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	main := e.repo.PushToMain(t, "main edit", map[string]string{"a.txt": "one\nTWO from main\nthree\n"})
	e.sendBackForConflict(it.ID)
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir); len(left) != 1 {
		t.Fatalf("stopped at %v", left)
	}
	a := agent("implementer", it.ID, "implement")
	testkit.WriteFile(t, dir, "b.txt", "b fixed while resolving\n")
	v, err := e.svc.Verify(e.ctx, "demo", a, it.ID)
	if err != nil || v.Passed || !strings.Contains(v.Text, "still stopped") || !strings.Contains(v.Text, "a.txt") {
		t.Fatalf("verify = %+v %v, want a refusal naming a.txt", v, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(got) != "b fixed while resolving\n" {
		t.Fatalf("b.txt = %q: the agent's edit was undone", got)
	}
	testkit.WriteFile(t, dir, "a.txt", "one\nTWO from main and from item\nthree\n")
	if v, err = e.svc.Verify(e.ctx, "demo", a, it.ID); err != nil || strings.Contains(v.Text, "still stopped") {
		t.Fatalf("verify after resolving = %+v %v", v, err)
	}
	if base := testkit.RunGit(t, dir, "merge-base", "HEAD", main); base != main {
		t.Fatal("the branch is not on main")
	}
	if got := testkit.RunGit(t, dir, "show", "HEAD:b.txt"); got != "b fixed while resolving" {
		t.Fatalf("b.txt at HEAD = %q", got)
	}
}

// git refused the merge queue's rebase over Barnraise's own files (I-139,
// twice): those are reset and the rebase runs again; a file of the item's
// own in the way is never reset.
func TestOnlyBarnraiseFilesInTheWay(t *testing.T) {
	ours := errors.New("git rebase --quiet --no-autostash 48754fd2: error: Your local changes to the following files would be overwritten by checkout:\n\t.barnraise/map.md\n\t.barnraise/memory/notes.jsonl\nPlease commit your changes or stash them before you switch branches.\nAborting\nerror: could not detach HEAD (exit 1)")
	if got := onlyBarnraiseFilesInTheWay(ours); !slices.Equal(got, []string{".barnraise/map.md", ".barnraise/memory/notes.jsonl"}) {
		t.Fatalf("got %v", got)
	}
	mixed := errors.New("error: Your local changes to the following files would be overwritten by checkout:\n\t.barnraise/map.md\n\tbastion.gd\nPlease commit your changes")
	if got := onlyBarnraiseFilesInTheWay(mixed); got != nil {
		t.Fatalf("the item's own file was taken for ours: %v", got)
	}
	if onlyBarnraiseFilesInTheWay(errors.New("CONFLICT (content)")) != nil || onlyBarnraiseFilesInTheWay(nil) != nil {
		t.Fatal("an unrelated error was read as files in the way")
	}
}

// one-more-bastion I-139 went back five times in eleven minutes: an agent had
// marked .barnraise/map.md and notes.jsonl skip-worktree (to merge main by
// hand), so restoring them did nothing and git refused every rebase of the
// merge queue over them. The marks are lifted and the rebase goes through.
func TestRebaseGoesThroughAnAgentsSkipWorktreeMark(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.txt": "one\n", ".barnraise/map.md": "map 0\n", ".barnraise/memory/notes.jsonl": "{}\n"}))
	it := e.ready("simple", "marked map", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"b.txt": "item\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	testkit.RunGit(t, dir, "update-index", "--skip-worktree", ".barnraise/map.md", ".barnraise/memory/notes.jsonl")
	testkit.WriteFile(t, dir, ".barnraise/map.md", "the agent's own map\n")
	testkit.WriteFile(t, dir, ".barnraise/memory/notes.jsonl", "{\"stale\":1}\n")
	main := e.repo.PushToMain(t, "main edit", map[string]string{".barnraise/map.md": "map 1\n", ".barnraise/memory/notes.jsonl": "{\"main\":1}\n"})
	testkit.RunGit(t, dir, "fetch", "-q", "origin")
	if _, err := e.svc.rebaseItem(e.ctx, e.p, e.item(it.ID), dir, main); err != nil {
		t.Fatalf("rebase refused: %v", err)
	}
	if base := testkit.RunGit(t, dir, "merge-base", "HEAD", main); base != main {
		t.Fatal("the branch is not on main")
	}
	if marks := testkit.RunGit(t, dir, "ls-files", "-v", ".barnraise"); strings.Contains(marks, "S ") {
		t.Fatalf("a skip-worktree mark stayed:\n%s", marks)
	}
}

// A session starts on main as it is when main changed the files the item
// changes (or the item has no change of its own yet): an agent cannot rebase
// in its sandbox, and one-more-bastion I-157 copied main's files into its
// worktree instead. Main moving elsewhere leaves the branch alone.
func TestSessionStartsOnMainWhenMainMovedUnderTheItem(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.txt": "one\n", "b.txt": "b\n"}))
	it := e.ready("simple", "behind main", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"a.txt": "one item\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	onMain := func() bool {
		main, _ := e.repo.Git.MainHead(e.ctx)
		return testkit.RunGit(t, dir, "merge-base", "HEAD", main) == main
	}
	// Main changes another file: no rebase.
	e.repo.PushToMain(t, "main elsewhere", map[string]string{"b.txt": "b main\n"})
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir); len(left) != 0 || onMain() {
		t.Fatalf("rebased though main did not touch the item's files (left %v)", left)
	}
	// Main changes the item's file next to its change: rebased before the session.
	e.repo.PushToMain(t, "main under the item", map[string]string{"a.txt": "zero\none\n"})
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir); len(left) != 0 || !onMain() {
		t.Fatalf("not on main after main changed the item's file (left %v)", left)
	}
	if got := testkit.RunGit(t, dir, "show", "HEAD:a.txt"); !strings.Contains(got, "item") {
		t.Fatalf("the item's change was lost: %q", got)
	}
}

// nobira I-6 waited for I-73, the repair of its device check; I-73 landed and
// the check ran again on I-6's old branch, failing on the line I-73 fixed.
// Before the check, the branch now holds what it waited for.
func TestCheckRunsOnTheRepairItWaitedFor(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"build.sh": "source x\n", "a.txt": "one\n"}))
	it := e.ready("simple", "app screen", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"a.txt": "one item\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	fixed := e.repo.PushToMain(t, "fix(build): run under bash", map[string]string{"build.sh": "exec bash x\n"})
	repair := e.ready("simple", "repair the build", "y")
	e.mutate(repair.ID, func(x *domain.Item) { x.Status, x.MergeCommit = domain.StatusIntegrated, fixed })
	e.mutate(it.ID, func(x *domain.Item) { x.Deps = []string{repair.ID} })

	e.svc.catchUpWithDeps(e.ctx, e.p, e.item(it.ID), dir)
	if base := testkit.RunGit(t, dir, "merge-base", "HEAD", fixed); base != fixed {
		t.Fatal("the branch does not hold the repair it waited for")
	}
	if got := testkit.RunGit(t, dir, "show", "HEAD:build.sh"); got != "exec bash x" {
		t.Fatalf("build.sh = %q", got)
	}
	if got := testkit.RunGit(t, dir, "show", "HEAD:a.txt"); got != "one item" {
		t.Fatalf("the item's change was lost: %q", got)
	}
}

// A rebase that may stop at conflicts is never started for a reviewer's
// session: one-more-bastion I-185's quick-look got a branch stopped at a
// conflict and sent the item back for it. The implementer's session gets it.
func TestNoStoppedRebaseForAReview(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.txt": "one\ntwo\nthree\n"}))
	it := e.ready("simple", "under review", "x")
	e.start(it.ID)
	dir := e.workspace(it.ID, map[string]string{"a.txt": "one\nTWO item\nthree\n"})
	if _, err := e.svc.commitStep(e.ctx, e.p, it.ID, "item work"); err != nil {
		t.Fatal(err)
	}
	e.repo.PushToMain(t, "main edit", map[string]string{"a.txt": "one\nTWO main\nthree\n"})
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "quick-look", dir); len(left) != 0 {
		t.Fatalf("a review session got a rebase stopped at %v", left)
	}
	if conflictRebaser(e.p).Unfinished(e.ctx, dir) {
		t.Fatal("a rebase is left halfway for the reviewer")
	}
	if left := e.svc.prepareRebase(e.ctx, e.p, e.item(it.ID), "implement", dir); len(left) != 1 {
		t.Fatalf("the implementer's session did not get the conflict to resolve: %v", left)
	}
}
