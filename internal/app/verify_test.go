package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/testkit"
)

// An agent verifies its work through Barnraise before it delivers: the
// checks of its delivery run once, on its commit, and the delivery reuses
// the passes instead of running them again.
func TestVerifyRunsTheDeliveryChecksOnce(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg))
	it := e.ready("simple", "Shared type", "web")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"backend/types.go": "package backend\n"})
	a := agent("implementer", it.ID, "implement")
	v, err := e.svc.Verify(e.ctx, "demo", a, "")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Passed || v.Commit == "" || !strings.Contains(v.Text, "Deliver now") || ranChecks(e) != "lint backend-test" {
		t.Fatalf("verify %+v ran %q", v, ranChecks(e))
	}
	e.mustDeliver(it.ID, domain.Delivery{})
	e.drive(it.ID)
	if got := ranChecks(e); got != "lint backend-test" {
		t.Fatalf("the delivery reruns what verify passed: %q", got)
	}
	e.wantStatus(it.ID, domain.StatusQueued, "integrate")
}

// A failure says what failed and runs nothing after it.
func TestVerifyReportsTheFirstFailure(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg))
	it := e.ready("simple", "Broken", "backend")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"backend/x.go": "package backend\n"})
	e.checks.Script("backend-test", testkit.CheckOutcome{Passed: false, Summary: "FAIL TestX"})
	v, err := e.svc.Verify(e.ctx, "demo", agent("implementer", it.ID, "implement"), it.ID)
	if err != nil || v.Passed || !strings.Contains(v.Text, "✗ backend-test: FAIL TestX") || !strings.Contains(v.Text, "backend-test failed") {
		t.Fatalf("%+v %v", v, err)
	}
	e.wantStatus(it.ID, domain.StatusInProgress, "implement")
}

func TestVerifyRefusals(t *testing.T) {
	e := newEnv(t, withGit())
	it := e.ready("simple", "Mine", "x")
	other := e.ready("simple", "Not mine", "x")
	e.start(it.ID)
	if _, err := e.svc.Verify(e.ctx, "demo", agent("implementer", it.ID, "implement"), other.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another item: %v", err)
	}
	if _, err := e.svc.Verify(e.ctx, "nope", owner(), it.ID); err == nil {
		t.Fatal("unknown project")
	}
	if _, err := e.svc.Verify(e.ctx, "demo", owner(), "bad id"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := e.svc.Verify(e.ctx, "demo", owner(), "I-999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown item: %v", err)
	}
	e.mutate(it.ID, func(x *domain.Item) { x.Step = "integrate" })
	if _, err := e.svc.Verify(e.ctx, "demo", owner(), it.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no check step ahead: %v", err)
	}
}

func TestCommandTimeoutLearnsFromTheProject(t *testing.T) {
	cfg := &domain.ProjectConfig{Checks: map[string]domain.CheckDef{"gate": {Timeout: 90 * time.Minute}, "deps": {}}}
	// Not learned yet: the configured timeout and a margin.
	if got := commandTimeout(cfg, nil); got != 100*time.Minute {
		t.Fatalf("configured: %s", got)
	}
	if got := commandTimeout(&domain.ProjectConfig{}, nil); got != 30*time.Minute {
		t.Fatalf("at least half an hour: %s", got)
	}
	// Learned: what a round of checks really takes, 90th percentile, +20%.
	learned := map[string]domain.CheckTiming{"gate": {Runs: 9, P90: 20 * time.Minute}, "deps": {Runs: 9, P90: 5 * time.Minute}}
	if got := commandTimeout(cfg, learned); got != 30*time.Minute {
		t.Fatalf("learned: %s", got)
	}
	if got := commandTimeout(cfg, map[string]domain.CheckTiming{"gate": {Runs: 9, P90: time.Minute}, "deps": {Runs: 9, P90: time.Second}}); got != 10*time.Minute {
		t.Fatalf("at least ten minutes: %s", got)
	}
	if got := commandTimeout(cfg, map[string]domain.CheckTiming{"gate": {Runs: 9, P90: 20 * time.Minute}, "deps": {Runs: 2}}); got != 100*time.Minute {
		t.Fatalf("a check with few runs keeps the configured one: %s", got)
	}
	if got := commandTimeout(cfg, map[string]domain.CheckTiming{"gate": {Runs: 9, P90: 10 * time.Hour}, "deps": {Runs: 9}}); got != 3*time.Hour {
		t.Fatalf("at most three hours: %s", got)
	}
}

// A verify asked again while the first runs waits for it: the checks run once.
func TestVerifyAskedTwiceRunsOnce(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg))
	it := e.ready("simple", "Twice", "backend")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"backend/x.go": "package backend\n"})
	a := agent("implementer", it.ID, "implement")
	c := &verifyCall{done: make(chan struct{}), res: VerifyResult{Text: "from the first"}}
	e.svc.verifying = map[string]*verifyCall{"demo/" + it.ID: c}
	got := make(chan VerifyResult)
	go func() { v, _ := e.svc.Verify(e.ctx, "demo", a, it.ID); got <- v }()
	close(c.done)
	if v := <-got; v.Text != "from the first" || ranChecks(e) != "" {
		t.Fatalf("%+v ran %q", v, ranChecks(e))
	}
}

func TestFocusBriefNamesTheFocusedTests(t *testing.T) {
	cfg := &domain.ProjectConfig{Checks: map[string]domain.CheckDef{
		"main": {Focus: "sh scripts/test.sh {files}"}, "web": {Focus: "pnpm vitest {files}", Areas: []string{"web"}}, "lint": {}}}
	got := focusBrief(cfg, &domain.Item{Area: "field"})
	if !strings.Contains(got, "main: `sh scripts/test.sh {files}`") || strings.Contains(got, "vitest") || !strings.Contains(got, "verify tool") {
		t.Fatalf("%q", got)
	}
	if focusBrief(&domain.ProjectConfig{}, &domain.Item{}) != "" {
		t.Fatal("no focus, nothing said")
	}
}

func TestVerifyEstimateFromLearnedTimings(t *testing.T) {
	cfg := &domain.ProjectConfig{Checks: map[string]domain.CheckDef{"main": {}, "web": {Areas: []string{"web"}}, "new": {}}}
	learned := map[string]domain.CheckTiming{"main": {Runs: 20, Median: 6 * time.Minute, P90: 8 * time.Minute},
		"web": {Runs: 20, Median: time.Minute, P90: time.Minute}, "new": {Runs: 2, Median: time.Hour}, "gone": {Runs: 9, Median: time.Hour}}
	typical, slow := verifyEstimate(cfg, &domain.Item{Area: "field"}, learned)
	if typical != 6*time.Minute || slow != 9*time.Minute+36*time.Second {
		t.Fatalf("%s %s", typical, slow)
	}
	if roundMinutes(6*time.Minute+20*time.Second) != "~6 min" || roundMinutes(40*time.Second) != "40s" {
		t.Fatal(roundMinutes(6 * time.Minute))
	}
	e := newEnv(t)
	if got := e.svc.checkTimings(e.ctx, e.p); len(got) != 0 {
		t.Fatalf("no runs yet: %v", got)
	}
}

// The delivery's check step waits for the item's verify running now and
// reuses its passes, instead of a second run of the same checks.
func TestCheckStepWaitsForTheRunningVerify(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg))
	it := e.ready("simple", "Joins", "backend")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"backend/x.go": "package backend\n"})
	c := &verifyCall{done: make(chan struct{})}
	e.svc.verifying = map[string]*verifyCall{"demo/" + it.ID: c}
	waited := make(chan struct{})
	go func() { e.svc.waitVerify(e.ctx, "demo", it.ID); close(waited) }()
	select {
	case <-waited:
		t.Fatal("returned while the verify runs")
	case <-time.After(50 * time.Millisecond):
	}
	close(c.done)
	<-waited
	e.svc.waitVerify(e.ctx, "demo", "I-999") // none running: returns at once
}

// A project with a file budget: verify and the delivery's check step
// refuse a file past the limit, in one sentence, before any check runs.
func TestFileBudgetRefusesAGiantFile(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg), withCfg(func(c *domain.ProjectConfig) {
		c.FileBudget = domain.FileBudget{Lines: 5, Grow: 1}
	}))
	it := e.ready("simple", "Grows a file", "web")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"backend/types.go": "package backend\n\n// 1\n// 2\n// 3\n// 4\n// 5\n"})
	a := agent("implementer", it.ID, "implement")
	v, err := e.svc.Verify(e.ctx, "demo", a, it.ID)
	if err != nil || v.Passed || !strings.Contains(v.Text, "backend/types.go has 7 lines, over the 5-line budget") || ranChecks(e) != "" {
		t.Fatalf("verify %+v %v ran %q", v, err, ranChecks(e))
	}
	e.mustDeliver(it.ID, domain.Delivery{})
	e.drive(it.ID)
	got := e.item(it.ID)
	if len(got.Rework) == 0 || !strings.Contains(got.Rework[len(got.Rework)-1].Reason, "file budget") {
		t.Fatalf("the check step let it through: %+v", got.Rework)
	}
}

// verify says whether the branch lands on main, so no agent rebases or merges
// main itself to find out (a note taught agents a workaround for that).
func TestVerifySaysWhetherTheBranchLandsOnMain(t *testing.T) {
	e := newEnv(t, withGit(), withCfg(partsCfg), withFiles(map[string]string{"a.txt": "one\ntwo\nthree\n"}))
	it := e.ready("simple", "lands", "web")
	e.start(it.ID)
	e.workspace(it.ID, map[string]string{"a.txt": "one\nTWO from item\nthree\n"})
	a := agent("implementer", it.ID, "implement")
	v, err := e.svc.Verify(e.ctx, "demo", a, it.ID)
	if err != nil || !strings.Contains(v.Text, "lands on main as it is") {
		t.Fatalf("verify = %q %v", v.Text, err)
	}
	e.repo.PushToMain(t, "main edit", map[string]string{"a.txt": "one\nTWO from main\nthree\n"})
	if err := e.repo.Git.Fetch(e.ctx); err != nil {
		t.Fatal(err)
	}
	testkit.WriteFile(t, e.svc.WorktreeDir("demo", it.ID), "b.txt", "touch\n")
	v, err = e.svc.Verify(e.ctx, "demo", a, it.ID)
	if err != nil || !strings.Contains(v.Text, "conflicts with main in a.txt") || !strings.Contains(v.Text, "Do not rebase or merge main yourself") {
		t.Fatalf("verify = %q %v", v.Text, err)
	}
}
