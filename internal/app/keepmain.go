package app

import (
	"context"
	"slices"
	"strings"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// Files an item cannot change keep main's content when it lands. The
// sandbox shows an agent the files the policy denies it (barnraise.yaml,
// .barnraise/**, CI workflows) and the existing files it locks (tests,
// check scripts) as read-only, so a rebase in the session cannot update
// them: they stay on disk as they were when the worktree was made, and the
// step's commit records that old content. An item delivered that way put
// back a day-old barnraise.yaml on main and undid the owner's settings.
// Nothing an item may not write can be part of its change.

// protectedChanges are the files of the change from main to head that the
// item could not write: the policy's deny_write, and lock_existing files
// main has that the item was not given.
func (s *Service) protectedChanges(ctx context.Context, p *Project, it *domain.Item, main, head string) []string {
	g := p.Ports().Git
	files, err := g.ChangedFiles(ctx, main, head)
	if err != nil {
		return nil
	}
	pol := p.Cfg().Policy
	var out []string
	unlocked := s.unlockedFor(ctx, p, it)
	for _, f := range files {
		// Barnraise's own files, written again after this at integration.
		if slices.Contains(ItemFiles, f) || f == domain.RepoMapFile || f == domain.NotesFile || strings.HasPrefix(f, ".barnraise-session/") {
			continue
		}
		denied := false
		for _, gl := range pol.DenyWrite {
			if domain.MatchGlob(gl, f) {
				denied = true
				break
			}
		}
		if !denied && !slices.Contains(unlocked, f) {
			for _, gl := range pol.LockExisting {
				if domain.MatchGlob(gl, f) && g.ExistsAt(ctx, main, f) {
					denied = true
					break
				}
			}
		}
		if denied {
			out = append(out, f)
		}
	}
	return out
}

// keepMainFiles puts main's content back for the files of the item's change
// it could not write, and commits that in the integration worktree.
func (s *Service) keepMainFiles(ctx context.Context, p *Project, it *domain.Item, dir, main string) error {
	g := p.Ports().Git
	head, err := g.Head(ctx, dir)
	if err != nil {
		return err
	}
	files := s.protectedChanges(ctx, p, it, main, head)
	if len(files) == 0 {
		return nil
	}
	if err := g.RestorePaths(ctx, dir, main, files...); err != nil {
		return err
	}
	if _, _, err := g.CommitAll(ctx, dir, it.ID+": keep main's "+strings.Join(files, ", ")+" (the item cannot change them)"); err != nil {
		return err
	}
	s.d.Log.Warn("an item brought files it cannot change; main's are kept", "project", p.Name, "item", it.ID, "files", strings.Join(files, ", "))
	return nil
}
