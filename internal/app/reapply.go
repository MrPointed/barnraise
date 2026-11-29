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
	if err := g.RestorePaths(ctx, dir, "HEAD", ".barnraise"); err != nil {
		s.d.Log.Debug("put .barnraise/ back before the rebase", "item", it.ID, "err", err)
	}
	rr, ok := g.(ports.ReusingRebaser)
	if !ok {
		return nil, g.Rebase(ctx, dir, onto)
	}
	out, err := rr.RebaseReusing(ctx, dir, onto)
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
