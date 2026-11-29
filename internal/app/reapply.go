package app

import (
	"context"
	"strings"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/ports"
)

// rebaseItem rebases the item's worktree in dir onto onto. When git
// resolved conflicts from resolutions it recorded earlier (rerere), it says
// so in the item's timeline and returns the files: the merge queue then runs
// every local check, never trusting a resolution it did not see checked.
func (s *Service) rebaseItem(ctx context.Context, p *Project, it *domain.Item, dir, onto string) ([]string, error) {
	g := p.Ports().Git
	// Barnraise's own files (.barnraise/, which no agent writes) may be left
	// changed in the worktree by its restore of them; git then refused the
	// rebase ("local changes would be overwritten") and the item went back to
	// its agent for rework it could not do. They go back to the branch's
	// copy; after the rebase, keepMainFiles gives them main's.
	s.resetBarnraiseFiles(ctx, p, it.ID, dir, nil)
	rr, ok := g.(ports.ReusingRebaser)
	if !ok {
		return nil, g.Rebase(ctx, dir, onto)
	}
	out, err := rr.RebaseReusing(ctx, dir, onto)
	if files := onlyBarnraiseFilesInTheWay(err); len(files) > 0 {
		// Something of Barnraise's wrote its own files between the reset and
		// the rebase: they are never the item's work, so they go back to the
		// branch's copy and the rebase runs once more, instead of a rework
		// round the agent cannot do (one-more-bastion I-139, twice in three
		// minutes, on .barnraise/map.md and .barnraise/memory/notes.jsonl).
		s.resetBarnraiseFiles(ctx, p, it.ID, dir, files)
		out, err = rr.RebaseReusing(ctx, dir, onto)
	}
	if err != nil {
		return nil, err
	}
	if len(out.Unioned) > 0 {
		// Both sides only added at the same place: kept both, main's first,
		// instead of sending the item back to its agent. The queue runs every
		// check on the result, so a union that does not hold goes back then.
		_, _ = s.emit(ctx, p, domain.EvConflictsReapplied, it.ID, "merge-queue", domain.Payload{
			Note:  "conflicts with main that were additions on both sides were resolved by keeping both (main's first): " + strings.Join(out.Unioned, ", "),
			Extra: map[string]any{"unioned": out.Unioned, "onto": onto},
		})
	}
	if len(out.Reapplied) == 0 {
		return out.Unioned, nil
	}
	files := make([]any, 0, len(out.Reapplied))
	for _, f := range out.Reapplied {
		files = append(files, f)
	}
	_, _ = s.emit(ctx, p, domain.EvConflictsReapplied, it.ID, "merge-queue", domain.Payload{
		Note:  "conflicts with main reapplied from a previous resolution: " + strings.Join(out.Reapplied, ", "),
		Extra: map[string]any{"files": files, "onto": onto},
	})
	return append(out.Reapplied, out.Unioned...), nil
}

// reappliedHint is added to a failed check's reason when the tree carried
// resolutions git reapplied, so the agent knows where to look.
func reappliedHint(files []string) string {
	if len(files) == 0 {
		return ""
	}
	return "; the conflicts in " + strings.Join(files, ", ") +
		" were resolved by Barnraise (a resolution recorded earlier with git rerere, or both sides' additions kept, main's first): if that resolution is wrong, rebase on main, run `git rerere forget <file>` when it was recorded, resolve again and continue"
}

// resetBarnraiseFiles puts Barnraise's own files in dir back to the branch's
// commit (files, or all of .barnraise/) and removes the untracked ones there.
func (s *Service) resetBarnraiseFiles(ctx context.Context, p *Project, itemID, dir string, files []string) {
	g := p.Ports().Git
	paths := files
	if len(paths) == 0 {
		paths = []string{".barnraise"}
	}
	s.clearIndexFlags(ctx, p, itemID, dir)
	if err := g.RestorePaths(ctx, dir, "HEAD", paths...); err != nil {
		s.d.Log.Warn("put .barnraise/ back before the rebase", "item", itemID, "err", err)
	}
	if c, ok := g.(interface {
		CleanUntracked(ctx context.Context, dir string, paths ...string) error
	}); ok {
		_ = c.CleanUntracked(ctx, dir, ".barnraise")
	}
}

// onlyBarnraiseFilesInTheWay returns the files git listed when it refused a
// rebase over local changes ("...would be overwritten by checkout: <files>
// Please commit..."), when every one is under .barnraise/; nil otherwise.
func onlyBarnraiseFilesInTheWay(err error) []string {
	if err == nil {
		return nil
	}
	msg := err.Error()
	_, rest, ok := strings.Cut(msg, "would be overwritten by checkout:")
	if !ok {
		return nil
	}
	if before, _, found := strings.Cut(rest, "Please commit"); found {
		rest = before
	}
	var files []string
	for _, f := range strings.Fields(rest) {
		if !strings.HasPrefix(f, ".barnraise/") {
			return nil // a file of the item's own is in the way: not ours to reset
		}
		files = append(files, f)
	}
	return files
}

// clearIndexFlags lifts the skip-worktree and assume-unchanged marks from
// Barnraise's own files in dir: with one, restoring the file does nothing and
// every rebase refuses to overwrite it.
func (s *Service) clearIndexFlags(ctx context.Context, p *Project, itemID, dir string) {
	c, ok := p.Ports().Git.(interface {
		ClearIndexFlags(ctx context.Context, dir string, paths ...string) ([]string, error)
	})
	if !ok {
		return
	}
	cleared, err := c.ClearIndexFlags(ctx, dir, ".barnraise")
	if err != nil {
		s.d.Log.Warn("clear the index marks on .barnraise/", "item", itemID, "err", err)
		return
	}
	if len(cleared) > 0 {
		_, _ = s.emit(ctx, p, domain.EvItemUpdated, itemID, "barnraise", domain.Payload{Note: "cleared the skip-worktree/assume-unchanged marks an agent left on Barnraise's files (they hid changes and stopped every rebase): " + strings.Join(cleared, ", ")})
	}
}
