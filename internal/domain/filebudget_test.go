package domain

import (
	"strings"
	"testing"
	"time"
)

func TestFileBudgetBreaks(t *testing.T) {
	b := FileBudget{Lines: 600, Grow: 15}
	for _, c := range []struct {
		path          string
		before, after int
		want          string
	}{
		{"enemy.gd", 0, 400, ""},
		{"enemy.gd", 0, 700, "over the 600-line budget: split it"},
		{"enemy.gd", 500, 650, "over the 600-line budget: split it"},
		{"bastion.gd", 3755, 3765, ""}, // wiring a new file in
		{"bastion.gd", 3755, 3800, "may grow by 15 at most"},
		{"bastion.gd", 3755, 3500, ""}, // shrinking is always fine
		{"locale/pt_BR.po", 1998, 2400, ""},
		{"backend/gerado/esquema.ts", 0, 5000, ""},
	} {
		got := b.Breaks(c.path, c.before, c.after)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s %d→%d: %q, want %q", c.path, c.before, c.after, got, c.want)
		}
	}
	if (FileBudget{}).Breaks("x.go", 0, 99999) != "" {
		t.Fatal("an unset budget broke")
	}
	if (FileBudget{Lines: 10, Exempt: []string{"docs/**"}}).Breaks("docs/a.md", 0, 50) != "" {
		t.Fatal("an exempt path broke")
	}
}

// Items created before the budget was set keep the plan they were given.
func TestFileBudgetSince(t *testing.T) {
	since := time.Date(2026, 11, 29, 11, 0, 0, 0, time.UTC)
	b := FileBudget{Lines: 600, Since: since}
	if b.Applies(since.Add(-time.Minute)) || !b.Applies(since) || !b.Applies(since.Add(time.Hour)) {
		t.Fatal("since is not where the budget starts")
	}
	if !(FileBudget{Lines: 600}).Applies(time.Time{}) || (FileBudget{Since: since}).Applies(since) {
		t.Fatal("without since every item, without lines none")
	}
}

// Godot's .uid and .import files beside a test are never the test: deleting
// an orphan one (one-more-bastion I-164) is not a locked change.
func TestIsLockedLeavesGeneratedCompanionsOut(t *testing.T) {
	globs := []string{"**/tests/**", "scripts/check*"}
	for f, want := range map[string]bool{
		"tests/plan_packing.gd":     true,
		"tests/plan_packing.gd.uid": false,
		"art/x.png.import":          false,
		"scripts/check.sh":          true,
		"src/app.go":                false,
	} {
		if got := IsLocked(globs, f); got != want {
			t.Errorf("IsLocked(%q) = %v, want %v", f, got, want)
		}
	}
}
