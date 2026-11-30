package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// squashBeforeRebase makes the branch in dir one commit on its fork point
// with onto, same tree, before a rebase meant to stop for an agent. Replayed
// commit by commit, a rebase stops at the first commit that conflicts; the
// agent resolved those files, and the next commit's conflict, found when
// Barnraise continued after the session, undid the whole rebase and sent the
// item back again (one-more-bastion I-232: tests/blug_hordes.gd, then
// tests/golden/replay.trace four minutes later). One commit stops once, with
// every conflict. Items land squashed, so nothing of the history is lost
// that main would keep; the subjects and trailers ride in the message.
func (r *Repo) squashBeforeRebase(ctx context.Context, dir, onto string) error {
	base, err := r.git(ctx, dir, "merge-base", "HEAD", onto)
	if err != nil {
		return nil // no fork point: let the rebase say what is wrong
	}
	base = strings.TrimSpace(base)
	count, err := r.git(ctx, dir, "rev-list", "--count", base+"..HEAD")
	if n, cerr := strconv.Atoi(strings.TrimSpace(count)); err != nil || cerr != nil || n < 2 {
		return nil
	}
	subjects, err := r.git(ctx, dir, "log", "--reverse", "--format=- %s", base+"..HEAD")
	if err != nil {
		return err
	}
	trailers, _ := r.git(ctx, dir, "log", "--format=%(trailers:only,unfold)", base+"..HEAD")
	var kept []string
	for l := range strings.SplitSeq(trailers, "\n") {
		if l = strings.TrimSpace(l); l != "" && !contains(kept, l) {
			kept = append(kept, l)
		}
	}
	msg := "squash the branch before a rebase on main\n\n" + strings.TrimSpace(subjects)
	if len(kept) > 0 {
		msg += "\n\n" + strings.Join(kept, "\n")
	}
	sha, err := r.git(ctx, dir, r.withIdentity(ctx, "commit-tree", "HEAD^{tree}", "-p", base, "-m", msg)...)
	if err != nil {
		return fmt.Errorf("squash before a rebase: %w", err)
	}
	if _, err := r.git(ctx, dir, "reset", "-q", "--soft", strings.TrimSpace(sha)); err != nil {
		return fmt.Errorf("squash before a rebase: %w", err)
	}
	return nil
}
