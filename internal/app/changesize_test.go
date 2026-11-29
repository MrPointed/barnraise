package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/testkit"
)

func TestMeasureDiff(t *testing.T) {
	diff := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n-x\n+y\n+z\n" +
		"diff --git a/art/hero.png b/art/hero.png\nBinary files differ\n" +
		"diff --git a/plan.md b/plan.md\n+++ b/plan.md\n+plan\n"
	got := measureDiff(diff, domain.MaxChange{Files: 1, Exclude: []string{"art/**"}})
	if got.Files != 1 || got.Lines != 3 {
		t.Fatalf("%+v", got)
	}
	if overMaxChange(ChangeSize{Files: 3, Lines: 10}, domain.MaxChange{Files: 2}) == "" || overMaxChange(ChangeSize{Files: 2}, domain.MaxChange{Files: 2}) != "" {
		t.Fatal("limit")
	}
}

// A delivery past items.max_change is refused with what to do; one within
// it goes on. Excluded files are not counted.
func TestDeliveryPastMaxChangeIsRefused(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(func(c *domain.ProjectConfig) {
		c.MaxChange = domain.MaxChange{Files: 2, Exclude: []string{"art/**"}}
	}))
	it := e.ready("simple", "Big change", "")
	e.next("implementer", it.ID)
	e.workspace(it.ID, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "art/x.png": "png"})
	_, err := e.deliver(it.ID, domain.Delivery{})
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "3 files (the limit is 2)") || !strings.Contains(err.Error(), "propose") {
		t.Fatalf("over the limit: %v", err)
	}
	dir := e.svc.WorktreeDir("demo", it.ID)
	testkit.RunGit(t, dir, "rm", "-q", "c.go")
	if _, err := e.deliver(it.ID, domain.Delivery{}); err != nil {
		t.Fatalf("within the limit (art not counted): %v", err)
	}
}

// Splitting a big file moves its code verbatim: each moved line counts once,
// not as a removal plus an addition (one-more-bastion I-145 moved 800 lines
// of lodge_menu.gd and measured 1650 against a 1500 limit). Plain lines
// (braces, blanks) never count as moved.
func TestMeasureDiffCountsMovedCodeOnce(t *testing.T) {
	diff := "diff --git a/big.gd b/big.gd\n--- a/big.gd\n+++ b/big.gd\n@@ -1,4 +1,1 @@\n" +
		"-func draw_page(page: int) -> void:\n-\tvar title := pages[page].title\n-}\n-keep_me_as_change()\n" +
		"diff --git a/page.gd b/page.gd\n--- /dev/null\n+++ b/page.gd\n@@ -0,0 +1,4 @@\n" +
		"+func draw_page(page: int) -> void:\n+\tvar title := pages[page].title\n+}\n+brand_new_line_of_code()\n"
	got := measureDiff(diff, domain.MaxChange{})
	// 8 changed lines; the two moved code lines count once each: 8 - 2 = 6.
	if got.Lines != 6 {
		t.Fatalf("%+v, want 6 lines", got)
	}
}
