package app

import (
	"context"

	"github.com/leandrodaf/barnraise/internal/domain"

	"github.com/leandrodaf/barnraise/internal/ports"
)

// MainCheckout is a checkout of main, set up as the project's worktrees
// are, for a check that failed on an item's branch to run once on main:
// red there too, the failure is main's or the machine's, not the item's, and
// the item is held instead of sent back. Each call gets its own checkout,
// so two checks comparing at once never share one; done removes it.
func (s *Service) MainCheckout(ctx context.Context, project string, spec ports.CheckSpec) (string, func()) {
	p, err := s.Project(project)
	if err != nil {
		return "", nil
	}
	g := p.Ports().Git
	if g == nil {
		return "", nil
	}
	main, err := g.MainHead(ctx)
	if err != nil {
		return "", nil
	}
	dir := s.WorktreeDir(p.Name, "_main-cmp-"+short(main)+"-"+domain.Slug(s.d.IDs.NewID(), 40))
	if err := g.AddDetachedWorktree(ctx, dir, main); err != nil {
		s.d.Log.Warn("checkout of main to compare a check", "project", p.Name, "item", spec.ItemID, "err", err)
		return "", nil
	}
	done := func() { _ = g.RemoveWorktree(context.WithoutCancel(ctx), dir) }
	if err := s.SetupWorktree(ctx, p, dir); err != nil {
		s.d.Log.Warn("setup of the main checkout to compare a check", "project", p.Name, "err", err)
		done()
		return "", nil
	}
	return dir, done
}
