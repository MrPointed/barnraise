package app

import (
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
)

func TestProposalGoalOnlyWhenTheLinkNamesIt(t *testing.T) {
	g := &domain.Goal{ID: "G-4", Name: "healthy architecture"}
	if id, no := proposalGoal(g, "G-4: bastion.gd under 40 variables"); id != "G-4" || no {
		t.Fatal(id, no)
	}
	if id, no := proposalGoal(g, "stage 8 of concept/tower-evolution.md"); id != "" || !no {
		t.Fatal(id, no)
	}
	if id, no := proposalGoal(g, "G-40 something"); id != "" || !no {
		t.Fatal("G-40 is not G-4", id, no)
	}
	if id, no := proposalGoal(nil, "G-4"); id != "" || no {
		t.Fatal(id, no)
	}
}

func TestGoalLineGivesNameAndEnd(t *testing.T) {
	e := newEnv(t)
	e.p.mu.Lock()
	if e.p.state.Goals == nil {
		e.p.state.Goals = map[string]*domain.Goal{}
	}
	e.p.state.Goals["G-4"] = &domain.Goal{ID: "G-4", Name: "Healthy architecture", DoneWhen: "every file under 600 lines", Active: true}
	e.p.mu.Unlock()
	if got := goalLine(e.p, "G-4"); !strings.Contains(got, "Healthy architecture") || !strings.Contains(got, "every file under 600 lines") {
		t.Fatal(got)
	}
	if got := goalLine(e.p, "G-9"); got != "Goal: G-9\n" {
		t.Fatal(got)
	}
	if goalLine(e.p, "") != "" {
		t.Fatal("no goal, no line")
	}
	// A feature the proposal did not tie to the goal stays out of it.
	res, err := e.svc.CreateItem(e.ctx, "demo", owner(), NewItem{Title: "tower", Kind: "feature", NoGoal: true})
	if err != nil || res.Item == nil || res.Item.GoalID != "" {
		t.Fatal(res.Item, err)
	}
}
