package app

import (
	"context"
	"regexp"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// What an item needs of the machine that implements it, beyond what its
// role needs. A project whose sessions take screenshots on a virtual
// display (policy.virtual_display) has items whose criteria ask for
// captures; a machine without Xvfb cannot take them, so the item came back
// from review again and again on it. Such an item goes to a machine with
// the xvfb label, and one held by a machine without it goes back to the
// queue for another.

// DisplayLabel is the label of a machine that can run a virtual display.
const DisplayLabel = "xvfb"

var captureWords = regexp.MustCompile(`(?i)screenshot|screen shot|shot\.sh|captur|before/after`)

// itemNeeds are the machine labels an item's implementation needs.
func itemNeeds(cfg *domain.ProjectConfig, it *domain.Item) []string {
	if cfg == nil || !cfg.Policy.VirtualDisplay {
		return nil
	}
	for _, c := range it.Criteria {
		if captureWords.MatchString(c.Text + " " + c.Check) {
			return []string{DisplayLabel}
		}
	}
	return nil
}

// itemFits reports whether a machine can run the role's step of an item.
// Only the implementer makes the captures; checks and reviews run anywhere.
func itemFits(cfg *domain.ProjectConfig, it *domain.Item, role string, m domain.Machine) bool {
	if role != "implementer" {
		return true
	}
	for _, need := range itemNeeds(cfg, it) {
		if !m.HasLabel(need) {
			return false
		}
	}
	return true
}

// releaseMisplaced gives back to the queue the items this machine holds at
// an implementer step it cannot run (itemFits), when some machine of the
// cluster can. Their work so far is committed; the item continues from its
// step elsewhere.
func (s *Service) releaseMisplaced(ctx context.Context, p *Project, m domain.Machine, cluster []domain.Machine) {
	cfg := p.Cfg()
	for _, it := range p.Snapshot().ItemList() {
		if it.Status != domain.StatusInProgress || it.Claim == nil || it.Claim.Machine != s.d.Machine {
			continue
		}
		f, err := cfg.FlowOf(it.Kind, it.Area)
		if err != nil {
			continue
		}
		st, ok := f.Step(it.Step)
		if !ok || itemFits(cfg, it, stepRole(st), m) {
			continue
		}
		p.mu.Lock()
		_, busy := p.running[it.ID]
		p.mu.Unlock()
		if busy {
			continue
		}
		other := false
		for _, o := range cluster {
			if o.Name != s.d.Machine && itemFits(cfg, it, stepRole(st), o) {
				other = true
				break
			}
		}
		if !other {
			continue // no machine can: keep it here rather than nowhere
		}
		_, _ = s.commitStep(ctx, p, it.ID, it.ID+": work saved before moving to a machine that can take its captures")
		_, err = s.mutateItem(ctx, p, it.ID, domain.EvItemReleased, "barnraise", func(x *domain.Item) error {
			x.Claim = nil
			x.Status = domain.StatusReady
			return nil
		}, domain.Payload{Note: "machine " + s.d.Machine + " has no virtual display (Xvfb) for this item's captures; another machine continues it from its step"})
		if err == nil {
			s.releaseLease(ctx, p, it.ID)
			s.d.Log.Info("item given back: this machine cannot take its captures", "project", p.Name, "item", it.ID)
		}
	}
}
