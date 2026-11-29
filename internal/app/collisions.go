package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/ports"
)

// olderCollision finds the item, older than it and not on main yet, whose
// branch cannot land together with head: the two change the same lines.
// The older one goes first and this one waits for it, instead of both
// going on and the later one being sent back round after round to resolve
// against each new state of the other (one-more-bastion I-124 lost hours
// to items that kept changing its files). Mechanical conflicts do not count.
func (s *Service) olderCollision(ctx context.Context, p *Project, it *domain.Item, head string, files []string) (string, []string) {
	col, ok := p.Ports().Git.(ports.Collider)
	if !ok || head == "" || len(files) == 0 {
		return "", nil
	}
	snap := p.Snapshot()
	var others []*domain.Item
	for _, o := range snap.ItemList() {
		if o.ID == it.ID || o.Branch == "" || (o.Status != domain.StatusInProgress && o.Status != domain.StatusQueued && o.Status != domain.StatusBlocked) {
			continue
		}
		if !o.CreatedAt.Before(it.CreatedAt) || domain.Contains(o.Deps, it.ID) {
			continue // the newer one waits; never two items waiting for each other
		}
		if len(o.FilesTouched) > 0 && !domain.FilesOverlap(files, o.FilesTouched) {
			continue // what it delivered so far touches none of these files
		}
		others = append(others, o)
	}
	sort.Slice(others, func(i, j int) bool { return others[i].CreatedAt.Before(others[j].CreatedAt) })
	for _, o := range others {
		for _, ref := range []string{o.Branch, "origin/" + o.Branch} {
			if left, err := col.Collisions(ctx, ref, head); err == nil {
				if len(left) > 0 {
					return o.ID, left
				}
				break
			}
		}
	}
	return "", nil
}

// collisionReason is the blocked step's reason, one sentence.
func collisionReason(other string, files []string) string {
	return fmt.Sprintf("its changes collide with %s, which started earlier and is not on main yet, in %s: it waits for %s to land, then this step runs again and the merge queue settles the rest",
		other, strings.Join(files, ", "), other)
}
