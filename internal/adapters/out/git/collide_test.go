package git

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// Two items' branches: a real conflict collides; two elements appended to
// the same list and changes to different files do not.
func TestCollisions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	r := New(f.c1, "origin", "main")
	write(t, f.c1, "kinds.gd", "enum Kind { IMP, HOUND }\n")
	write(t, f.c1, "test.gd", "a\ncheck(count == 17)\nb\n")
	g(t, f.c1, "add", "-A")
	g(t, f.c1, "commit", "-q", "-m", "base")
	base := g(t, f.c1, "rev-parse", "HEAD")
	branch := func(name string, files map[string]string) string {
		g(t, f.c1, "checkout", "-q", "-b", name, base)
		for p, c := range files {
			write(t, f.c1, p, c)
		}
		g(t, f.c1, "add", "-A")
		g(t, f.c1, "commit", "-q", "-m", name)
		return g(t, f.c1, "rev-parse", "HEAD")
	}
	older := branch("older", map[string]string{"kinds.gd": "enum Kind { IMP, HOUND, MATINTA }\n", "test.gd": "a\ncheck(count == 16)\nb\n"})
	newer := branch("newer", map[string]string{"kinds.gd": "enum Kind { IMP, HOUND, BARKSHIELD }\n", "test.gd": "a\ncheck(count == 14)\nb\n"})
	listOnly := branch("list", map[string]string{"kinds.gd": "enum Kind { IMP, HOUND, BLUG }\n"})
	elsewhere := branch("elsewhere", map[string]string{"other.gd": "x\n"})

	if got, err := r.Collisions(ctx, older, newer); err != nil || !slices.Equal(got, []string{"test.gd"}) {
		t.Fatalf("older/newer = %v %v, want only test.gd", got, err)
	}
	if got, err := r.Collisions(ctx, older, listOnly); err != nil || len(got) != 0 {
		t.Fatalf("two list elements collide: %v %v", got, err)
	}
	if got, err := r.Collisions(ctx, older, elsewhere); err != nil || len(got) != 0 {
		t.Fatalf("different files collide: %v %v", got, err)
	}
}

// Both marks come off, each in its own call (given together, git applies
// only the last).
func TestClearIndexFlags(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	r := New(f.c1, "origin", "main")
	write(t, f.c1, ".barnraise/map.md", "m\n")
	write(t, f.c1, ".barnraise/notes.jsonl", "n\n")
	write(t, f.c1, "keep.txt", "k\n")
	g(t, f.c1, "add", "-A")
	g(t, f.c1, "commit", "-q", "-m", "x")
	g(t, f.c1, "update-index", "--skip-worktree", ".barnraise/map.md", "keep.txt")
	g(t, f.c1, "update-index", "--assume-unchanged", ".barnraise/notes.jsonl")
	got, err := r.ClearIndexFlags(ctx, "", ".barnraise")
	if err != nil || len(got) != 2 {
		t.Fatalf("cleared %v %v", got, err)
	}
	if marks := g(t, f.c1, "ls-files", "-v"); !strings.Contains(marks, "H .barnraise/map.md") || !strings.Contains(marks, "H .barnraise/notes.jsonl") || !strings.Contains(marks, "S keep.txt") {
		t.Fatalf("marks after: %q (keep.txt is outside the paths and keeps its mark)", marks)
	}
}
