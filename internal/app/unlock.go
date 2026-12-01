package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// Existing tests, references and check scripts are locked for agents: a
// change to one could hide a regression. When the change is the right one
// (the owner decided it), the owner, or the autopilot for the owner, lets
// that item change those files; nobody edits them by hand.

// UnlockFiles lets an item change locked files.
func (s *Service) UnlockFiles(ctx context.Context, project string, a Actor, itemID string, files []string, why string) (*domain.Item, error) {
	p, err := s.Project(project)
	if err != nil {
		return nil, err
	}
	if err := a.Require(ScopeApprove, p.Name); err != nil {
		return nil, err
	}
	id, err := domain.NormalizeItemID(itemID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	var clean, grant []string
	for _, f := range files {
		f = strings.TrimSpace(strings.Trim(strings.TrimSpace(f), "`'\""))
		if f == "" {
			continue
		}
		c := path.Clean(strings.TrimPrefix(f, "./"))
		if path.IsAbs(c) || c == "." || strings.HasPrefix(c, "../") || c == ".." {
			return nil, fmt.Errorf("%w: %q is not a path in the repository", ErrInvalid, f)
		}
		locked := false
		for _, g := range p.Cfg().Policy.LockExisting {
			if domain.MatchGlob(g, c) {
				locked = true
				break
			}
		}
		if locked {
			clean = append(clean, c)
			continue
		}
		// A file of the project's own deny_write: only a person who owns
		// the project lets an item change it (nobira I-103: the owner said
		// yes to editing scripts/etapas-por-caminho, and nothing could make
		// that answer take effect).
		if denied(p.Cfg().Policy.DenyWrite, c) {
			if a.Kind != ActorOwner {
				return nil, fmt.Errorf("%w: %s is in the project's deny_write; only the owner can let an item change it", ErrForbidden, c)
			}
			if !domain.Grantable([]string{c}, c) {
				return nil, fmt.Errorf("%w: %s is one of Barnraise's own protected paths; nothing grants it", ErrForbidden, c)
			}
			grant = append(grant, c)
			continue
		}
		return nil, fmt.Errorf("%w: %s is not a locked file; the agent may change it already", ErrInvalid, c)
	}
	if len(clean) == 0 && len(grant) == 0 {
		return nil, fmt.Errorf("%w: name the locked files to unlock", ErrInvalid)
	}
	note := "unlocked " + strings.Join(append(append([]string(nil), clean...), grant...), ", ") + ": " + strings.TrimSpace(why)
	return s.mutateItem(ctx, p, id, domain.EvItemUpdated, actorName(a), func(it *domain.Item) error {
		for _, f := range clean {
			if !domain.Contains(it.Unlocked, f) {
				it.Unlocked = append(it.Unlocked, f)
			}
		}
		for _, f := range grant {
			if !domain.Contains(it.Granted, f) {
				it.Granted = append(it.Granted, f)
			}
		}
		return nil
	}, domain.Payload{Note: note})
}

// unlockOption reads the advisor's "UNLOCK path, path" suggestion.
func unlockOption(option string) ([]string, bool) {
	o := strings.TrimSpace(option)
	if !strings.HasPrefix(o, "UNLOCK") {
		return nil, false
	}
	var out []string
	for _, f := range pathRe.FindAllString(o, -1) {
		f = strings.TrimRight(f, ".:;")
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out, len(out) > 0
}

// pathRe finds the repository paths an option names. Agents write the
// option in prose ("UNLOCK tests/a.gd e UNLOCK tests/b.gd: add one line"):
// splitting it on spaces sent "e" and "add" to UnlockFiles, which refused
// the whole unlock, and one-more-bastion I-216's approved edits were sent
// back as changes to locked files.
var pathRe = regexp.MustCompile(`[A-Za-z0-9_.-]*[A-Za-z0-9_-]/[A-Za-z0-9_./-]*[A-Za-z0-9_-]|[A-Za-z0-9_-]+\.[A-Za-z0-9]{1,6}\b`)

// lockedOnly keeps the files the project's policy locks.
func lockedOnly(p *Project, files []string) []string {
	var out []string
	for _, f := range files {
		for _, g := range p.Cfg().Policy.LockExisting {
			if domain.MatchGlob(g, path.Clean(strings.TrimPrefix(f, "./"))) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// unlockByAnswer applies the unlock an answered option names: the owner's
// answer used to record the choice and unlock nothing (only the advisor's
// did), so an agent told "unlocked" stayed refused.
func (s *Service) unlockByAnswer(ctx context.Context, p *Project, a Actor, itemID, choice, why string) error {
	files, ok := unlockOption(choice)
	if !ok || itemID == "" {
		return nil
	}
	var keep []string
	for _, f := range files {
		if len(lockedOnly(p, []string{f})) == 1 || (a.Kind == ActorOwner && denied(p.Cfg().Policy.DenyWrite, f) && domain.Grantable([]string{f}, f)) {
			keep = append(keep, f)
		}
	}
	if len(keep) == 0 {
		return nil
	}
	_, err := s.UnlockFiles(ctx, p.Name, a, itemID, keep, why)
	return err
}

// retryOption is the option of a question that goes on with the step: the
// recommended one, or the first.
func retryOption(q *domain.Question) string {
	for _, o := range q.Options {
		if o.Recommended {
			return o.Label
		}
	}
	if len(q.Options) > 0 {
		return q.Options[0].Label
	}
	return ""
}

// editOption reads "EDIT {json}": the item fields the advisor records
// (criteria, deps, area, size, priority, title, clarifications cleared).
func editOption(option string) (ItemPatch, bool, error) {
	rest, ok := strings.CutPrefix(option, "EDIT")
	if !ok {
		if rest, ok = strings.CutPrefix(option, "edit"); !ok {
			return ItemPatch{}, false, nil
		}
	}
	var in struct {
		ItemPatch
		Clear bool `json:"clear_clarifications"`
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(rest)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return ItemPatch{}, true, fmt.Errorf("%w: option EDIT needs a JSON object of item fields: %v", ErrInvalid, err)
	}
	patch := in.ItemPatch
	if in.Clear {
		none := []string{}
		patch.Clarifications = &none
	}
	if patch.Branch != nil || patch.Kind != nil || patch.Class != nil {
		return ItemPatch{}, true, fmt.Errorf("%w: option EDIT records criteria, dependencies, area, size, priority and title only", ErrInvalid)
	}
	return patch, true, nil
}

// moveOnOption is the option of a question that lets the item go on once
// what it waited for is recorded: one that does not stop, abandon or hand
// the decision to the owner, the recommended first.
func moveOnOption(q *domain.Question) string {
	stops := func(label string) bool {
		l := strings.ToLower(label)
		for _, w := range []string{"owner", "dono", "abandon", "desistir", "close", "fechar", "parado", "stays", "fica parado", "contorn", "workaround"} {
			if strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	for _, o := range q.Options {
		if o.Recommended && !stops(o.Label) {
			return o.Label
		}
	}
	for _, o := range q.Options {
		if !stops(o.Label) {
			return o.Label
		}
	}
	return retryOption(q)
}

// applyAdvice applies the answer the advisor suggests on a decision: a
// question's option, a proposal's verdict, an approval, an unlock (then the
// step goes on), or leaves it to the owner (OWNER). left reports the last.
func (s *Service) applyAdvice(ctx context.Context, p *Project, a Actor, thread, awaits string, last *domain.DiscussionMessage, reason string) (left bool, err error) {
	option := strings.TrimSpace(last.SuggestOption)
	if option == "" || strings.EqualFold(option, "owner") {
		why := strings.TrimSpace(last.SuggestNote)
		if why == "" {
			why = last.Text
		}
		return true, s.leaveToOwner(ctx, p, last, why)
	}
	if files, ok := unlockOption(option); ok {
		snap := p.Snapshot()
		itemID := last.ItemID
		if q := snap.Questions[thread]; q != nil && q.ItemID != "" {
			itemID = q.ItemID
		}
		if itemID == "" {
			return false, fmt.Errorf("%w: %s names no item to unlock files for", ErrInvalid, thread)
		}
		if files = lockedOnly(p, files); len(files) == 0 {
			return false, fmt.Errorf("%w: %q names no locked file", ErrInvalid, option)
		}
		if _, err := s.UnlockFiles(ctx, p.Name, a, itemID, files, reason); err != nil {
			return false, err
		}
		if q := snap.Questions[thread]; q != nil && q.Open() {
			_, err = s.Answer(ctx, p.Name, a, thread, retryOption(q), reason)
		}
		return false, err
	}
	if patch, ok, perr := editOption(option); ok {
		if perr != nil {
			return false, perr
		}
		snap := p.Snapshot()
		itemID := last.ItemID
		if q := snap.Questions[thread]; q != nil && q.ItemID != "" {
			itemID = q.ItemID
		}
		if itemID == "" && !strings.HasPrefix(thread, "Q-") && !strings.HasPrefix(thread, "P-") {
			itemID = thread
		}
		if itemID == "" {
			return false, fmt.Errorf("%w: %s names no item to edit", ErrInvalid, thread)
		}
		patch.Reason = reason
		if _, err := s.UpdateItem(ctx, p.Name, a, itemID, patch); err != nil {
			return false, err
		}
		if q := snap.Questions[thread]; q != nil && q.Open() {
			_, err = s.Answer(ctx, p.Name, a, thread, moveOnOption(q), reason)
		}
		return false, err
	}
	switch {
	case strings.HasPrefix(thread, "Q-"):
		_, err = s.Answer(ctx, p.Name, a, thread, option, reason)
	case strings.HasPrefix(thread, "P-"):
		_, err = s.DecideProposal(ctx, p.Name, a, thread, strings.ToLower(option), reason)
	case awaits != "":
		err = s.Approve(ctx, p.Name, a, thread, awaits, strings.HasPrefix(strings.ToLower(option), "approve"), reason)
	default:
		err = fmt.Errorf("%w: only a question, a proposal or an approval can be decided for you", ErrInvalid)
	}
	return false, err
}

// unlockedFor is what the item may change of the locked files: what was
// unlocked for it, and the locked files an item it depends on created. The
// parts of one split piece of work build on each other: part 1's test
// asserts what part 2 is there to change (one-more-bastion I-137's test
// said the Blug has no enemy kind yet, and I-138, which gives it one,
// stopped to ask the owner). A test older than the chain stays locked.
func (s *Service) unlockedFor(ctx context.Context, p *Project, it *domain.Item) []string {
	out := append([]string(nil), it.Unlocked...)
	g := p.Ports().Git
	locks := p.Cfg().Policy.LockExisting
	if g == nil || len(locks) == 0 {
		return out
	}
	// The locked files an approved plan names (the item is past its plan's
	// approval), whatever recorded the approval.
	for _, f := range s.planNamedLocked(ctx, p, it) {
		if !domain.Contains(out, f) {
			out = append(out, f)
		}
	}
	if len(it.Deps) == 0 {
		return out
	}
	snap := p.Snapshot()
	chain := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		if chain[id] || len(chain) > 50 {
			return
		}
		chain[id] = true
		if d := snap.Items[id]; d != nil {
			for _, x := range d.Deps {
				walk(x)
			}
		}
	}
	for _, d := range it.Deps {
		walk(d)
	}
	for id := range chain {
		d := snap.Items[id]
		if d == nil {
			continue
		}
		for _, f := range d.FilesTouched {
			if domain.Contains(out, f) || !matchesAny(locks, f) {
				continue
			}
			commits, err := g.Log(ctx, "--diff-filter=A", "-n", "1", "--", f)
			if err == nil && len(commits) == 1 && chain[commits[0].Trailers["Barnraise-Item"]] {
				out = append(out, f)
			}
		}
	}
	return out
}

func matchesAny(globs []string, f string) bool { return domain.IsLocked(globs, f) }

// unlockPlannedFiles unlocks for the item the locked files its approved
// plan names: the plan says which existing test changes and how, and its
// approver read that. The agent then asked again before each edit and
// waited on the owner (one-more-bastion I-139: Q-176 approved five test
// edits, the lock stayed, and Q-177 asked the same).
func (s *Service) unlockPlannedFiles(ctx context.Context, p *Project, it *domain.Item) {
	g := p.Ports().Git
	locks := p.Cfg().Policy.LockExisting
	if g == nil || len(locks) == 0 {
		return
	}
	plan, err := os.ReadFile(filepath.Join(s.WorktreeDir(p.Name, it.ID), "plan.md"))
	if err != nil || len(plan) == 0 {
		return
	}
	main, err := g.MainHead(ctx)
	if err != nil || main == "" {
		return
	}
	files, err := g.ListFiles(ctx, main, ".")
	if err != nil {
		return
	}
	text := string(plan)
	var named []string
	for _, f := range files {
		if matchesAny(locks, f) && !domain.Contains(it.Unlocked, f) && strings.Contains(text, f) {
			named = append(named, f)
		}
	}
	if len(named) == 0 {
		return
	}
	if _, err := s.UnlockFiles(ctx, p.Name, System(), it.ID, named, "named in the approved plan"); err != nil {
		s.d.Log.Warn("unlock the files the approved plan names", "item", it.ID, "err", err)
	}
}

// planNamedLocked lists the locked files of main that the item's plan.md
// names, when the item is past the approval of that plan.
func (s *Service) planNamedLocked(ctx context.Context, p *Project, it *domain.Item) []string {
	f, err := p.Cfg().FlowOf(it.Kind, it.Area)
	if err != nil {
		return nil
	}
	approved := false
	cur := f.Index(it.Step)
	for i, st := range f.Steps {
		if st.Type == domain.StepApproval && i < cur && approvalWhat(p, it, st) == "plan" {
			approved = true
			break
		}
	}
	if !approved {
		return nil
	}
	plan, err := os.ReadFile(filepath.Join(s.WorktreeDir(p.Name, it.ID), "plan.md"))
	if err != nil || len(plan) == 0 {
		return nil
	}
	main, err := p.Ports().Git.MainHead(ctx)
	if err != nil || main == "" {
		return nil
	}
	files, err := p.Ports().Git.ListFiles(ctx, main, ".")
	if err != nil {
		return nil
	}
	text := string(plan)
	var out []string
	for _, f := range files {
		if domain.IsLocked(p.Cfg().Policy.LockExisting, f) && strings.Contains(text, f) {
			out = append(out, f)
		}
	}
	return out
}

// denied reports a path one of the globs denies writing.
func denied(globs []string, rel string) bool {
	for _, g := range globs {
		if domain.MatchGlob(g, rel) {
			return true
		}
	}
	return false
}
