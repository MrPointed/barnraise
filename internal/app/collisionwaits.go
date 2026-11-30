package app

import (
	"context"
	"strings"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// dropCollisionWaits takes ids out of the item's deps and collision waits.
func dropCollisionWaits(it *domain.Item, ids []string) {
	if len(ids) == 0 {
		return
	}
	drop := map[string]bool{}
	for _, id := range ids {
		drop[id] = true
	}
	keep := func(in []string) []string {
		var out []string
		for _, d := range in {
			if !drop[d] {
				out = append(out, d)
			}
		}
		return out
	}
	it.Deps = keep(it.Deps)
	it.CollisionWaits = keep(it.CollisionWaits)
}

// reweighCollisionWaits lets an item go on when the item it waits for, by a
// collision, no longer goes first (domain.GoesFirst: a priority changed).
// The step runs again and finds the collision under the current order;
// the other item then waits for this one, never both.
func (s *Service) reweighCollisionWaits(ctx context.Context, p *Project) {
	snap := p.Snapshot()
	for _, it := range snap.ItemList() {
		if len(it.CollisionWaits) == 0 {
			continue
		}
		var stale []string
		for _, id := range it.CollisionWaits {
			if o := snap.Items[id]; o == nil || !domain.GoesFirst(o, it) {
				stale = append(stale, id)
			}
		}
		if len(stale) == 0 {
			continue
		}
		_, err := s.mutateItem(ctx, p, it.ID, domain.EvItemUpdated, "barnraise", func(x *domain.Item) error {
			dropCollisionWaits(x, stale)
			return nil
		}, domain.Payload{Note: "no longer waits for " + strings.Join(stale, ", ") + ": this item goes first now (priority, then age)"})
		if err != nil {
			s.d.Log.Warn("collision waits not reweighed", "project", p.Name, "item", it.ID, "err", err)
			continue
		}
		s.d.Log.Info("collision waits dropped", "project", p.Name, "item", it.ID, "waited_for", stale)
		s.runtime.Poke()
	}
}
