package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/ports"
)

// VerifyResult is what an agent learns from verifying its work before it
// delivers: the checks its delivery would run, on its commit.
type VerifyResult struct {
	Commit  string               `json:"commit"`
	Step    string               `json:"step"`
	Passed  bool                 `json:"passed"`
	Pending bool                 `json:"pending,omitempty"`
	Results []domain.CheckResult `json:"results"`
	Text    string               `json:"text"`
}

// Verify runs, through Barnraise, the checks the item's delivery would run,
// on the work committed now, and records them. An agent ran the whole
// check itself before delivering (535 times in 546 sessions of one project)
// and the delivery then ran it again; a pass recorded here is the pass of
// the delivery when nothing changes in between, so the check runs once.
// The agent gets a short summary, not the check's whole output.
func (s *Service) Verify(ctx context.Context, project string, a Actor, itemID string) (VerifyResult, error) {
	// A command the session cut (its timeout, the agent stopping it) must
	// not throw the run away: the checks finish and are recorded, and the
	// next verify or the delivery reuses their passes.
	ctx = context.WithoutCancel(ctx)
	key := verifyKey(project, itemID, a)
	s.verifyMu.Lock()
	if c, running := s.verifying[key]; running {
		// The same item's verify, asked again while it runs (the first
		// command was cut): wait for it instead of running the checks twice.
		s.verifyMu.Unlock()
		<-c.done
		return c.res, c.err
	}
	c := &verifyCall{done: make(chan struct{})}
	if s.verifying == nil {
		s.verifying = map[string]*verifyCall{}
	}
	s.verifying[key] = c
	s.verifyMu.Unlock()
	defer func() {
		s.verifyMu.Lock()
		delete(s.verifying, key)
		s.verifyMu.Unlock()
		close(c.done)
	}()
	c.res, c.err = s.verify(ctx, project, a, itemID)
	return c.res, c.err
}

// verifyKey names an item's verify: by project and item, whatever form the
// id was given in, so the delivery's check step finds it too.
func verifyKey(project, itemID string, a Actor) string {
	if itemID == "" {
		itemID = a.ItemID
	}
	if id, err := domain.NormalizeItemID(itemID); err == nil {
		itemID = id
	}
	return project + "/" + itemID
}

// waitVerify waits for the item's verify running now, if any: the check
// step started a second run of the same checks on the same commit while
// the first still waited for a slot (two 50-minute runs of one check on one commit).
// Its passes are then reused like any other on the commit.
func (s *Service) waitVerify(ctx context.Context, project, itemID string) {
	s.verifyMu.Lock()
	c, running := s.verifying[project+"/"+itemID]
	s.verifyMu.Unlock()
	if !running {
		return
	}
	select {
	case <-c.done:
	case <-ctx.Done():
	}
}

type verifyCall struct {
	done chan struct{}
	res  VerifyResult
	err  error
}

func (s *Service) verify(ctx context.Context, project string, a Actor, itemID string) (VerifyResult, error) {
	p, err := s.Project(project)
	if err != nil {
		return VerifyResult{}, err
	}
	if err := a.Require(ScopeDeliver, p.Name); err != nil {
		return VerifyResult{}, err
	}
	if itemID == "" {
		itemID = a.ItemID
	}
	id, err := domain.NormalizeItemID(itemID)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if a.Kind == ActorAgent && a.ItemID != "" && a.ItemID != id {
		return VerifyResult{}, fmt.Errorf("%w: a session verifies its own item (%s)", ErrForbidden, a.ItemID)
	}
	if s.d.Checks == nil {
		return VerifyResult{}, errors.New("no check runner")
	}
	it := p.Snapshot().Items[id]
	if it == nil {
		return VerifyResult{}, fmt.Errorf("%w: item %s", ErrNotFound, id)
	}
	st, ok := nextCheckStep(p, it)
	if !ok {
		return VerifyResult{}, fmt.Errorf("%w: %s has no check step after %s", ErrInvalid, id, it.Step)
	}
	dir := s.WorktreeDir(p.Name, id)
	if cr := conflictRebaser(p); cr != nil && cr.Unfinished(ctx, dir) {
		// The rebase Barnraise stopped for the agent: finish it when every
		// conflict is resolved; otherwise say what is left, and never undo
		// the resolution made so far (the commit below would).
		left, err := cr.ContinueRebase(ctx, dir, rebaseSides())
		if err != nil || len(left) > 0 || cr.Unfinished(ctx, dir) {
			why := "conflict markers are left in " + strings.Join(left, ", ")
			if err != nil {
				why = truncate(err.Error(), 400)
			}
			return VerifyResult{Step: st.Name, Text: "Not verified: the rebase on main is still stopped (" + why + "). Resolve those files by editing them, then verify again. Nothing was undone."}, nil
		}
	}
	if _, err := s.commitStep(ctx, p, id, "wip: verify "+it.ID); err != nil {
		return VerifyResult{}, err
	}
	in := s.checkInputs(ctx, p, it, dir)
	out := VerifyResult{Commit: in.head, Step: st.Name}
	var b strings.Builder
	if locked := s.lockedChanges(ctx, p, in.main, in.lockFiles, it.ID); len(locked) > 0 {
		out.Text = "Not verified: your change edits locked files (existing tests, references or check scripts), and the delivery fails for that alone. Put them back and add new tests instead: " + strings.Join(locked, ", ")
		return out, nil
	}
	if over := s.budgetBreaks(ctx, p, it, in.main, in.head, in.lockFiles); len(over) > 0 {
		out.Text = "Not verified: the delivery fails the file budget: " + strings.Join(over, "; ")
		return out, nil
	}
	started := s.d.Clock.Now()
	round, err := s.runChecksFor(ctx, p, it, dir, s.checkNames(p, st), in, st.Scope == "all")
	if err != nil {
		return out, err
	}
	out.Results, out.Pending = round.results, round.pending
	out.Passed = round.failedFirst == "" && !round.pending
	ran := 0
	for _, r := range round.results {
		mark := "✓"
		if !r.Passed {
			mark = "✗"
		}
		if !strings.HasPrefix(r.Summary, "skipped") {
			ran++
		}
		fmt.Fprintf(&b, "%s %s: %s\n", mark, r.Check, truncate(strings.TrimSpace(r.Summary), 1500))
	}
	switch {
	case round.pending:
		b.WriteString("\nSome checks run elsewhere and report later: deliver, and their result comes with it.")
	case round.mainRed != "":
		fmt.Fprintf(&b, "\n%s is red on main too: it says nothing about your change. Deliver as usual; Barnraise holds the item until main is repaired.", round.mainRed)
	case out.Passed:
		fmt.Fprintf(&b, "\nAll passed on %s in %s. Deliver now: if you change nothing else, the delivery reuses these passes and does not run them again.",
			short(in.head), s.d.Clock.Now().Sub(started).Round(time.Second))
	default:
		fmt.Fprintf(&b, "\n%s failed. Fix it and verify again; the full log is in the check's log file.", round.failedFirst)
	}
	if ran == 0 && !round.pending {
		b.WriteString(" (Nothing ran: the change needs no check, or every pass was reused.)")
	}
	b.WriteString("\n" + s.mergeWithMain(ctx, p, in.main, in.head))
	out.Text = b.String()
	return out, nil
}

// learnedMargin is what a learned duration gets on top: 20% more than
// the time that covers nine runs in ten.
const learnedMargin = 1.2

// commandTimeout is how long one command of an agent session may run. Once
// the project's checks have run enough here, it is what one round of them
// really takes (the sum of their 90th percentiles) plus 20%, at least ten
// minutes; before that, the longest configured check and a margin. At most
// three hours. A command cut by it loses nothing: verify finishes its
// checks anyway, and the next verify reuses their passes.
func commandTimeout(cfg *domain.ProjectConfig, learned map[string]domain.CheckTiming) time.Duration {
	var round time.Duration
	known := true
	for n := range cfg.Checks {
		t, ok := learned[n]
		if !ok || t.Runs < domain.MinTimingRuns {
			known = false
			break
		}
		round += t.P90
	}
	if known && len(cfg.Checks) > 0 {
		return min(max(time.Duration(float64(round)*learnedMargin), 10*time.Minute), 3*time.Hour)
	}
	longest := 20 * time.Minute
	for _, c := range cfg.Checks {
		longest = max(longest, c.Timeout)
	}
	return min(max(longest+10*time.Minute, 30*time.Minute), 3*time.Hour)
}

// checkTimings are how long the project's checks took in the last two
// weeks, read again every ten minutes.
func (s *Service) checkTimings(ctx context.Context, p *Project) map[string]domain.CheckTiming {
	now := s.d.Clock.Now()
	s.timingsMu.Lock()
	defer s.timingsMu.Unlock()
	if c, ok := s.timings[p.Name]; ok && now.Sub(c.at) < 10*time.Minute {
		return c.v
	}
	evs, err := s.d.Store.Query(ctx, ports.EventQuery{Project: p.Name, Types: []string{domain.EvCheckCompleted}, Since: now.Add(-14 * 24 * time.Hour)})
	if err != nil {
		return nil
	}
	var rs []domain.CheckResult
	for _, e := range evs {
		if pl, err := e.DecodePayload(); err == nil && pl.Check != nil {
			rs = append(rs, *pl.Check)
		}
	}
	v := domain.LearnCheckTimings(rs)
	if s.timings == nil {
		s.timings = map[string]timingsAt{}
	}
	s.timings[p.Name] = timingsAt{at: now, v: v}
	return v
}

type timingsAt struct {
	at time.Time
	v  map[string]domain.CheckTiming
}

// verifyEstimate says how long the item's verify usually takes here: the
// checks that apply to its area, one after the other.
func verifyEstimate(cfg *domain.ProjectConfig, it *domain.Item, learned map[string]domain.CheckTiming) (typical, slow time.Duration) {
	for n, t := range learned {
		c, ok := cfg.Checks[n]
		if !ok || t.Runs < domain.MinTimingRuns || len(c.Areas) > 0 && !domain.Contains(c.Areas, domain.AreaName(it.Area)) {
			continue
		}
		typical += t.Median
		slow += time.Duration(float64(t.P90) * learnedMargin)
	}
	return typical, slow
}

// nextCheckStep is the first check step at or after the item's step: the
// one its delivery leads to.
func nextCheckStep(p *Project, it *domain.Item) (domain.StepDef, bool) {
	f, err := p.Cfg().FlowOf(it.Kind, it.Area)
	if err != nil {
		return domain.StepDef{}, false
	}
	at := false
	for _, st := range f.Steps {
		if st.Name == it.Step {
			at = true
		}
		if at && st.Type == domain.StepCheck {
			return st, true
		}
	}
	return domain.StepDef{}, false
}

// mergeWithMain says in one line whether the branch lands on main as it is:
// agents rebased or merged main themselves to find out (it breaks halfway in
// their sandbox) and kept a note on how to work around it. Barnraise rebases
// the branch itself in the merge queue, settling what needs no judgement.
func (s *Service) mergeWithMain(ctx context.Context, p *Project, main, head string) string {
	col, ok := p.Ports().Git.(ports.Collider)
	if !ok || main == "" || head == "" {
		return ""
	}
	left, err := col.Collisions(ctx, main, head)
	switch {
	case err != nil:
		return ""
	case len(left) == 0:
		return "Main: this branch lands on main as it is (Barnraise rebases it in the merge queue). Do not rebase or merge main yourself."
	default:
		return "Main: conflicts with main in " + strings.Join(left, ", ") + ". Do not rebase or merge main yourself: deliver, and if the merge queue cannot settle them it sends the item back with the branch already rebased and only those conflicts left to resolve."
	}
}
