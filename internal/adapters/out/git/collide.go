package git

import (
	"context"
	"errors"
	"strings"
)

// Collisions merges the commits a and b in memory, without touching any
// worktree, and returns the files whose conflicts no mechanical resolution
// settles: the changes two items make that cannot both land as they are.
// Insertions on both sides, list elements and lines added next to a change
// are settled the way the merge queue settles them, so they do not count.
func (r *Repo) Collisions(ctx context.Context, a, b string) ([]string, error) {
	out, err := r.git(ctx, "", "-c", "merge.conflictStyle=diff3", "merge-tree", "--write-tree", "--name-only", "--no-messages", a, b)
	if err == nil {
		return nil, nil // merges cleanly
	}
	ce, ok := errors.AsType[*CmdError](err)
	if !ok || ce.ExitCode != 1 {
		return nil, err
	}
	text := out
	if text == "" {
		text = ce.Stdout
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) < 2 {
		return nil, nil
	}
	tree := strings.TrimSpace(lines[0])
	var left []string
	for _, f := range lines[1:] {
		f = strings.TrimSpace(f)
		if f == "" || contains(left, f) {
			continue
		}
		content, serr := r.git(ctx, "", "show", tree+":"+f)
		if serr == nil && !hasMarkers([]byte(content)) {
			continue // a conflict git reports, settled in the tree (a rename)
		}
		if serr == nil {
			if _, _, rest := resolveMechanical(content); rest == 0 {
				continue
			}
		}
		left = append(left, f) // a real conflict, or a file deleted on one side
	}
	return left, nil
}
