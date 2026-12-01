package app

import (
	"errors"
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

// one-more-bastion's stage 5-8 proposals were written against G-4: the
// owner moves their items into G-5, or out of any goal.
func TestOwnerMovesAnItemIntoAGoal(t *testing.T) {
	e := newEnv(t)
	e.p.mu.Lock()
	if e.p.state.Goals == nil {
		e.p.state.Goals = map[string]*domain.Goal{}
	}
	e.p.state.Goals["G-5"] = &domain.Goal{ID: "G-5", Name: "Towers", Active: true}
	e.p.mu.Unlock()
	res, err := e.svc.CreateItem(e.ctx, "demo", owner(), NewItem{Title: "brazier", Kind: "feature", NoGoal: true})
	if err != nil || res.Item.GoalID != "" {
		t.Fatal(res.Item, err)
	}
	g5, none, bad := "G-5", "none", "G-9"
	it, err := e.svc.UpdateItem(e.ctx, "demo", owner(), res.Item.ID, ItemPatch{GoalID: &g5})
	if err != nil || it.GoalID != "G-5" || it.Lane != domain.LaneFor("feature", it.Priority, true, false) {
		t.Fatal(it, err)
	}
	if _, err := e.svc.UpdateItem(e.ctx, "demo", owner(), res.Item.ID, ItemPatch{GoalID: &bad}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown goal", err)
	}
	if _, err := e.svc.UpdateItem(e.ctx, "demo", advisorActor, res.Item.ID, ItemPatch{GoalID: &none}); err == nil {
		t.Fatal("only the owner moves goals")
	}
	if it, err := e.svc.UpdateItem(e.ctx, "demo", owner(), res.Item.ID, ItemPatch{GoalID: &none}); err != nil || it.GoalID != "" {
		t.Fatal(it, err)
	}
}
