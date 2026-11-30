package app

import (
	"fmt"
	"regexp"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// proposalGoal decides whether an approved proposal's item joins the active
// goal: only when its goal link names the goal's id. Every feature used to
// join it by default, and an agent that saw only "Goal: G-4" took the goal
// for its item's theme: one-more-bastion's refactoring goal (G-4) counted
// seven tower features, none of the refactoring, and the refactoring items
// went to the improvements lane.
func proposalGoal(g *domain.Goal, link string) (goalID string, noGoal bool) {
	if g == nil {
		return "", false
	}
	if regexp.MustCompile(`\b` + regexp.QuoteMeta(g.ID) + `\b`).MatchString(link) {
		return g.ID, false
	}
	return "", true
}

// goalLine tells an agent which goal the item serves and when that goal is
// done, never the bare id.
func goalLine(p *Project, goalID string) string {
	if goalID == "" {
		return ""
	}
	g := p.Snapshot().Goals[goalID]
	if g == nil {
		return fmt.Sprintf("Goal: %s\n", goalID)
	}
	return fmt.Sprintf("Goal: %s — %s. Done when: %s\n", g.ID, g.Name, g.DoneWhen)
}
