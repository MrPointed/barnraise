package domain

import (
	"strings"
	"testing"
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
