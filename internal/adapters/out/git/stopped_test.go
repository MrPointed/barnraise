package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/ports"
)

// A rebase Barnraise starts for an agent stops only at the conflicts the
// agent must resolve: Barnraise's own files take main's side and the item's
// memory keeps the branch's. After the agent edits the file, the rebase
// finishes; one left stopped can be undone, back to the branch as it was.
func TestStoppedRebaseForAnAgent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	r := New(f.c1, "origin", "main")
	write(t, f.c1, ".barnraise/map.md", "map 0\n")
	write(t, f.c1, "plan.md", "plan 0\n")
	g(t, f.c1, "add", "-A")
	g(t, f.c1, "commit", "-q", "-m", "barnraise files")
	main0 := g(t, f.c1, "rev-parse", "HEAD")
	if err := r.EnsureBranch(ctx, "b", main0); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	if err := r.AddWorktree(ctx, wt, "b"); err != nil {
		t.Fatal(err)
	}
	write(t, wt, "a.txt", "one\nTWO from item\nthree\n")
	write(t, wt, ".barnraise/map.md", "map from the item\n")
	write(t, wt, "plan.md", "plan of the item\n")
	before, _, err := r.CommitAll(ctx, wt, "item edit")
	if err != nil {
		t.Fatal(err)
	}

	write(t, f.c1, "a.txt", "one\nTWO from main\nthree\n")
	write(t, f.c1, ".barnraise/map.md", "map 1\n")
	write(t, f.c1, "plan.md", "plan on main\n")
	g(t, f.c1, "commit", "-q", "-am", "main edit")
	onto := g(t, f.c1, "rev-parse", "HEAD")
	sides := ports.RebaseSides{Onto: []string{".barnraise/"}, Own: []string{"plan.md"}}

	left, err := r.StartRebase(ctx, wt, onto, sides)
	if err != nil || !slices.Equal(left, []string{"a.txt"}) {
		t.Fatalf("start = %v %v, want stopped at a.txt", left, err)
	}
	if !r.Unfinished(ctx, wt) {
		t.Fatal("the rebase did not stay stopped")
	}
	if left, err := r.ContinueRebase(ctx, wt, sides); err != nil || !slices.Equal(left, []string{"a.txt"}) {
		t.Fatalf("continue with markers left = %v %v", left, err)
	}
	write(t, wt, "a.txt", "one\nTWO from main and from item\nthree\n")
	if left, err := r.ContinueRebase(ctx, wt, sides); err != nil || len(left) != 0 {
		t.Fatalf("continue = %v %v", left, err)
	}
	if r.Unfinished(ctx, wt) {
		t.Fatal("the rebase did not finish")
	}
	if base := g(t, wt, "merge-base", "HEAD", onto); base != onto {
		t.Fatal("the branch is not on main")
	}
	for file, want := range map[string]string{".barnraise/map.md": "map 1\n", "plan.md": "plan of the item\n", "a.txt": "one\nTWO from main and from item\nthree\n"} {
		if got, _ := os.ReadFile(filepath.Join(wt, file)); string(got) != want {
			t.Fatalf("%s = %q, want %q", file, got, want)
		}
	}
	if st := g(t, wt, "status", "--porcelain"); st != "" {
		t.Fatalf("worktree dirty: %q", st)
	}

	// Stopped and never resolved: undone, the branch as it was.
	g(t, wt, "reset", "-q", "--hard", before)
	if left, err := r.StartRebase(ctx, wt, onto, sides); err != nil || len(left) != 1 {
		t.Fatalf("start again = %v %v", left, err)
	}
	if err := r.AbortUnfinished(ctx, wt); err != nil {
		t.Fatal(err)
	}
	if r.Unfinished(ctx, wt) {
		t.Fatal("still unfinished after the abort")
	}
	if h, _ := r.Head(ctx, wt); h != before {
		t.Fatal("head moved after the abort")
	}
}

// The agent resolves the conflict and also fixes a file that was not in
// conflict. git refuses --continue with that edit unstaged ("You must edit
// all merge conflicts..."), and the whole resolution used to be undone:
// I-132 of one-more-bastion lost it five rounds in a row.
func TestStoppedRebaseKeepsTheAgentsOtherEdits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	r := New(f.c1, "origin", "main")
	write(t, f.c1, "test.txt", "test 0\n")
	g(t, f.c1, "add", "-A")
	g(t, f.c1, "commit", "-q", "-m", "test file")
	main0 := g(t, f.c1, "rev-parse", "HEAD")
	if err := r.EnsureBranch(ctx, "b", main0); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	if err := r.AddWorktree(ctx, wt, "b"); err != nil {
		t.Fatal(err)
	}
	write(t, wt, "a.txt", "one\nTWO from item\nthree\n")
	if _, _, err := r.CommitAll(ctx, wt, "item edit"); err != nil {
		t.Fatal(err)
	}
	write(t, f.c1, "a.txt", "one\nTWO from main\nthree\n")
	g(t, f.c1, "commit", "-q", "-am", "main edit")
	onto := g(t, f.c1, "rev-parse", "HEAD")
	sides := ports.RebaseSides{}

	if left, err := r.StartRebase(ctx, wt, onto, sides); err != nil || !slices.Equal(left, []string{"a.txt"}) {
		t.Fatalf("start = %v %v, want stopped at a.txt", left, err)
	}
	write(t, wt, "a.txt", "one\nTWO from main and from item\nthree\n")
	write(t, wt, "test.txt", "test fixed for main\n")
	if left, err := r.ContinueRebase(ctx, wt, sides); err != nil || len(left) != 0 {
		t.Fatalf("continue = %v %v", left, err)
	}
	if r.Unfinished(ctx, wt) {
		t.Fatal("the rebase did not finish")
	}
	for file, want := range map[string]string{"a.txt": "one\nTWO from main and from item\nthree\n", "test.txt": "test fixed for main\n"} {
		if got := g(t, wt, "show", "HEAD:"+file); got+"\n" != want {
			t.Fatalf("%s at HEAD = %q, want %q", file, got, want)
		}
	}
}

// The rebase Barnraise stops for an agent resolves the blocks that need no
// judgement first: the agent gets only the file whose conflict needs it, and
// in it only that block, with the base between the two sides.
func TestStoppedRebaseLeavesTheAgentOnlyRealConflicts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	r := New(f.c1, "origin", "main")
	write(t, f.c1, "kinds.gd", "enum Kind { IMP, HOUND }\n")
	write(t, f.c1, "test.gd", "a\ncheck(count == 17)\nb\n")
	g(t, f.c1, "add", "-A")
	g(t, f.c1, "commit", "-q", "-m", "kinds")
	main0 := g(t, f.c1, "rev-parse", "HEAD")
	if err := r.EnsureBranch(ctx, "b", main0); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	if err := r.AddWorktree(ctx, wt, "b"); err != nil {
		t.Fatal(err)
	}
	write(t, wt, "kinds.gd", "enum Kind { IMP, HOUND, BARKSHIELD }\n")
	write(t, wt, "test.gd", "a\ncheck(count == 14)\nb\n")
	if _, _, err := r.CommitAll(ctx, wt, "barkshield"); err != nil {
		t.Fatal(err)
	}
	write(t, f.c1, "kinds.gd", "enum Kind { IMP, HOUND, MATINTA }\n")
	write(t, f.c1, "test.gd", "a\ncheck(count == 16)\nb\n")
	g(t, f.c1, "commit", "-q", "-am", "matinta")
	onto := g(t, f.c1, "rev-parse", "HEAD")

	left, err := r.StartRebase(ctx, wt, onto, ports.RebaseSides{})
	if err != nil || !slices.Equal(left, []string{"test.gd"}) {
		t.Fatalf("start = %v %v, want only test.gd left", left, err)
	}
	if got, _ := os.ReadFile(filepath.Join(wt, "kinds.gd")); string(got) != "enum Kind { IMP, HOUND, MATINTA, BARKSHIELD }\n" {
		t.Fatalf("kinds.gd = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(wt, "test.gd")); !strings.Contains(string(got), "||||||| ") {
		t.Fatalf("test.gd has no base section for the agent:\n%s", got)
	}
}

// One-more-bastion I-232: the item's first commit conflicted on one file and
// a later one on another. The rebase for the agent stops once, with both.
func TestStartRebaseStopsOnceWithEveryCommitsConflicts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	r := New(f.c1, "origin", "main")
	write(t, f.c1, "a.txt", "a\n")
	write(t, f.c1, "b.txt", "b\n")
	g(t, f.c1, "add", "-A")
	g(t, f.c1, "commit", "-q", "-m", "two files")
	main0 := g(t, f.c1, "rev-parse", "HEAD")
	if err := r.EnsureBranch(ctx, "b", main0); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	if err := r.AddWorktree(ctx, wt, "b"); err != nil {
		t.Fatal(err)
	}
	write(t, wt, "a.txt", "a from item\n")
	if _, _, err := r.CommitAll(ctx, wt, "first\n\nBarnraise-Item: I-9"); err != nil {
		t.Fatal(err)
	}
	write(t, wt, "b.txt", "b from item\n")
	if _, _, err := r.CommitAll(ctx, wt, "second\n\nBarnraise-Item: I-9"); err != nil {
		t.Fatal(err)
	}
	write(t, f.c1, "a.txt", "a from main\n")
	write(t, f.c1, "b.txt", "b from main\n")
	g(t, f.c1, "commit", "-q", "-am", "main edits")
	onto := g(t, f.c1, "rev-parse", "HEAD")

	left, err := r.StartRebase(ctx, wt, onto, ports.RebaseSides{})
	slices.Sort(left)
	if err != nil || !slices.Equal(left, []string{"a.txt", "b.txt"}) {
		t.Fatalf("start = %v %v, want one stop at a.txt and b.txt", left, err)
	}
	write(t, wt, "a.txt", "a from both\n")
	write(t, wt, "b.txt", "b from both\n")
	if left, err := r.ContinueRebase(ctx, wt, ports.RebaseSides{}); err != nil || len(left) != 0 || r.Unfinished(ctx, wt) {
		t.Fatalf("continue = %v %v", left, err)
	}
	msg := g(t, wt, "log", "-1", "--format=%B")
	if !strings.Contains(msg, "- first") || !strings.Contains(msg, "- second") || strings.Count(msg, "Barnraise-Item: I-9") != 1 {
		t.Fatalf("message %q", msg)
	}
}
