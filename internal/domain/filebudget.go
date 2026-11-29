package domain

import (
	"fmt"
	"strings"
	"time"
)

// FileBudget keeps a project's files small enough for an agent to read
// and for two items to change without meeting in the same lines: a file
// stays under Lines, and a file already over it may grow by Grow lines at
// most (the few that wire a new file in), so new code goes into files of
// its own. Lines 0 turns it off.
type FileBudget struct {
	Lines  int      `json:"lines,omitempty"`
	Grow   int      `json:"grow,omitempty"`
	Exempt []string `json:"exempt,omitempty"`
	// Since spares the items created before the budget was set: their
	// plans were made without it, and sending them back costs a session.
	Since time.Time `json:"since,omitzero"`
}

// Applies reports whether the budget binds an item created at created.
func (b FileBudget) Applies(created time.Time) bool {
	return b.Lines > 0 && (b.Since.IsZero() || !created.Before(b.Since))
}

// budgetExempt are files that are data, not code an agent reads whole.
var budgetExempt = []string{"*.json", "*.lock", "*-lock.yaml", "*.lock.yaml", "*.sum", "*.svg", "*.csv", "*.po", "*.pot", "*.import", "*.uid", "*.tscn", "*.tres", "CHANGELOG.md", "**/generated/**", "**/gerado/**", ".barnraise/**"}

// Breaks says why a change of path from before to after lines breaks the
// budget, or "" when it does not. before is 0 for a new file.
func (b FileBudget) Breaks(path string, before, after int) string {
	if b.Lines <= 0 || after <= b.Lines || after <= before {
		return ""
	}
	for _, g := range append(append([]string{}, budgetExempt...), b.Exempt...) {
		if MatchGlob(g, path) || (!strings.Contains(g, "/") && MatchGlob(g, baseName(path))) {
			return ""
		}
	}
	if before > b.Lines {
		if after-before <= b.Grow {
			return ""
		}
		return fmt.Sprintf("%s grew from %d to %d lines; it is over the %d-line budget and may grow by %d at most: put the new code in a file of its own and wire it in", path, before, after, b.Lines, b.Grow)
	}
	return fmt.Sprintf("%s has %d lines, over the %d-line budget: split it by responsibility", path, after, b.Lines)
}

func baseName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
