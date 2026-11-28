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

// Adopting another cluster's item. Two Barnraise clusters on one repository
// keep off each other's items (claims) and files (foreignwork.go), but when
// one cluster's item stops moving, the other could only start a new item on
// the same subject and leave the first one claimed: two items on one piece
// of work, and the first could wake up and finish it too. Adopting it says
// so in the repository: a handover lease names the adopting cluster's
// machine and its new item. The adopting cluster continues the work on the
// same branch; the other cluster, which reads the handovers as it renews
// its work, stops its sessions and closes its own item as done by the new
// one. The lease is taken with a compare-and-swap, so of two clusters
// adopting the same item, one wins.

const handoverPrefix = "handover/"

func handoverKey(itemID string) string { return handoverPrefix + itemID }

// handoverEvery is how often a machine looks for its cluster's items that
// another cluster adopted.
const handoverEvery = 2 * time.Minute

// AdoptOptions shape an adoption.
type AdoptOptions struct {
	// Force adopts an item that is still moving (its owner agreed).
	Force bool
	// Fresh starts the new item from main instead of the item's branch.
	Fresh bool
	// Title, Body and Priority replace what the adoption writes.
	Title, Body, Priority string
}

// Adopt takes over another cluster's item: a new item here continues it, and
// the other cluster stops and closes its own.
func (s *Service) Adopt(ctx context.Context, project string, a Actor, foreignID string, o AdoptOptions) (*domain.Item, error) {
	p, err := s.Project(project)
	if err != nil {
		return nil, err
	}
	if err := a.Require(ScopeItemsWrite, p.Name); err != nil {
		return nil, err
	}
	id, err := domain.NormalizeItemID(foreignID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if _, ours := p.Snapshot().Items[id]; ours {
		return nil, fmt.Errorf("%w: %s is an item of this cluster: `barnraise takeover %s` takes it from its agent", ErrInvalid, id, id)
	}
	arb, g := p.Ports().Arbiter, p.Ports().Git
	if arb == nil || g == nil {
		return nil, fmt.Errorf("%w: this project has no shared repository to adopt from", ErrInvalid)
	}
	// Read the other clusters' work as it is now, not as the last pass saw it.
	p.mu.Lock()
	p.foreignAt = time.Time{}
	p.mu.Unlock()
	s.refreshForeignWork(ctx, p, s.d.Clock.Now())
	f := s.foreignItem(p, id)
	if f == nil {
		return nil, fmt.Errorf("%w: no other cluster is working on %s (no claim with a pushed branch)", ErrNotFound, id)
	}
	if !f.Stale && !o.Force {
		moved := "it has not committed yet"
		if !f.Moved.IsZero() {
			moved = "its branch last moved " + f.Moved.Local().Format("Mon 15:04")
		}
		return nil, fmt.Errorf("%w: %s is still moving on %s (%s); ask its owner, then adopt it with --force", ErrConflict, id, def(f.Machine, "another cluster"), moved)
	}
	if info, err := arb.Inspect(ctx, handoverKey(id)); err == nil && info.Held {
		return nil, fmt.Errorf("%w: %s was already adopted by %s", ErrConflict, id, info.Holder)
	}

	title, body := o.Title, o.Body
	if title == "" {
		title = "Continue " + id
		if f.Title != "" {
			title += ": " + f.Title
		}
	}
	plan := ""
	if b, err := g.Show(ctx, f.SHA, "plan.md"); err == nil {
		plan = strings.TrimSpace(string(b))
	}
	if body == "" {
		why := "its machine stopped renewing it"
		if f.Idle {
			why = "its branch stopped moving on " + f.Moved.Local().Format("2006-01-02 15:04")
		}
		body = fmt.Sprintf("Adopted from %s, another cluster's item on this repository (machine %s, branch %s): %s. "+
			"Continue what it set out to do, keeping its author's intent; its own plan is below.", id, def(f.Machine, "unknown"), f.Branch, why)
		if o.Fresh {
			body += " Start from main: its branch is a reference (git show " + f.Branch + "), not a base."
		}
		if plan != "" {
			body += "\n\n" + truncate(plan, 6000)
		}
	}
	files := f.Files
	if len(files) > 20 {
		files = files[:20]
	}
	res, err := s.CreateItem(ctx, p.Name, a, NewItem{Title: truncate(title, 120), Body: body, Kind: "improvement",
		Priority: def(o.Priority, "P1"), Anchors: domain.Anchors{Files: files},
		Criteria: []domain.Criterion{{Text: "WHEN the item is delivered, THE SYSTEM SHALL do what " + id + " set out to do, as its plan says", Check: "the plan's own verification, recorded in the item"}}})
	if err != nil {
		return nil, err
	}
	if res.Item == nil {
		return nil, fmt.Errorf("%w: the item became a proposal (%s)", ErrConflict, res.Note)
	}
	it := res.Item
	undo := func(why string) {
		_, _ = s.CloseItem(context.WithoutCancel(ctx), p.Name, System(), it.ID, "abandoned", "", why)
	}
	if _, err := arb.Claim(ctx, handoverKey(id), s.d.Machine+" "+it.ID); err != nil {
		undo("the adoption of " + id + " did not go through: " + err.Error())
		if errors.Is(err, ports.ErrTaken) {
			return nil, fmt.Errorf("%w: another cluster adopted %s first", ErrConflict, id)
		}
		return nil, err
	}
	if !o.Fresh {
		branch := f.Branch
		if it, err = s.UpdateItem(ctx, p.Name, a, it.ID, ItemPatch{Branch: &branch}); err != nil {
			return nil, err
		}
	}
	s.d.Log.Info("adopted another cluster's item", "project", p.Name, "item", id, "as", it.ID, "from", f.Machine)
	p.mu.Lock()
	p.foreignAt = time.Time{} // it is no one else's work now
	p.mu.Unlock()
	return it, nil
}

// foreignItem is the other cluster's item id this machine knows of, nil
// when none.
func (s *Service) foreignItem(p *Project, id string) *foreignWork {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.foreign {
		if p.foreign[i].ID == id {
			f := p.foreign[i]
			return &f
		}
	}
	return nil
}

// adoptedIDs are the items some cluster adopted: no one else's work any more.
func (s *Service) adoptedIDs(ctx context.Context, p *Project) map[string]bool {
	out := map[string]bool{}
	arb := p.Ports().Arbiter
	if arb == nil {
		return out
	}
	keys, err := arb.List(ctx, handoverPrefix)
	if err != nil {
		return out
	}
	for _, k := range keys {
		out[strings.TrimPrefix(k, handoverPrefix)] = true
	}
	return out
}

// yieldAdopted stops and closes this cluster's items that another cluster
// adopted. The machine holding the housekeeping does it, every
// handoverEvery; closing stops the sessions on every machine.
func (s *Service) yieldAdopted(ctx context.Context, p *Project, now time.Time) {
	arb := p.Ports().Arbiter
	if arb == nil {
		return
	}
	p.mu.Lock()
	_, duty := p.leases[HousekeepingKey]
	due := now.Sub(p.handoverAt) >= handoverEvery
	if due && duty {
		p.handoverAt = now
	}
	p.mu.Unlock()
	if !due || !duty {
		return
	}
	snap := p.Snapshot()
	for id := range s.adoptedIDs(ctx, p) {
		it, ours := snap.Items[id]
		if !ours || it.Status.Terminal() {
			continue
		}
		info, err := arb.Inspect(ctx, handoverKey(id))
		if err != nil || !info.Held {
			continue
		}
		machine, newID, _ := strings.Cut(info.Holder, " ")
		if machine == s.d.Machine {
			continue // adopted here (the same id on two clusters is not possible)
		}
		note := fmt.Sprintf("adopted by the cluster of %s, which continues it as %s on branch %s", machine, def(newID, "a new item"), def(it.Branch, "its branch"))
		if _, err := s.CloseItem(ctx, p.Name, System(), id, "done_by", def(newID, machine), note); err != nil {
			s.d.Log.Warn("yield an adopted item", "project", p.Name, "item", id, "err", err)
			continue
		}
		s.d.Log.Info("an item was adopted by another cluster", "project", p.Name, "item", id, "by", info.Holder)
		s.notifyOwner(ctx, p, "item_adopted", id+" was adopted by another cluster", strings.ToUpper(note[:1])+note[1:]+".")
	}
}
