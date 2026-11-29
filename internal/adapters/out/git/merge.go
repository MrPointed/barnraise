package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/leandrodaf/barnraise/internal/ports"
)

var _ ports.ReusingRebaser = (*Repo)(nil)

// reusedRe matches git's notice that rerere resolved a file from a
// resolution recorded earlier: "Resolved" when it only rewrote the file,
// "Staged" when rerere.autoupdate also staged it.
var reusedRe = regexp.MustCompile(`(?m)^(?:Resolved|Staged) '(.+)' using previous resolution\.`)

// maxRebaseStops bounds the continue loop of one rebase.
const maxRebaseStops = 500

// Rebase rebases the branch checked out in dir onto rev onto. Conflicts git
// resolves from recorded resolutions (rerere) are continued; any other
// conflict aborts the rebase, leaving dir as it was, and returns
// ports.ErrConflict naming the files.
func (r *Repo) Rebase(ctx context.Context, dir, onto string) error {
	_, err := r.RebaseReusing(ctx, dir, onto)
	return err
}

// RebaseReusing is Rebase that also reports the files whose conflicts were
// resolved from a recorded resolution.
func (r *Repo) RebaseReusing(ctx context.Context, dir, onto string) (ports.RebaseOutcome, error) {
	var out ports.RebaseOutcome
	_, err := r.git(ctx, dir, r.withIdentity(ctx, "rebase", "--quiet", "--no-autostash", onto)...)
	for stop := 0; err != nil; stop++ {
		if !r.rebaseInProgress(ctx, dir) {
			return out, err
		}
		reused := reusedFiles(err)
		unmerged, _ := r.git(ctx, dir, "diff", "--name-only", "--diff-filter=U", "-z")
		var left []string
		unionedHere := 0
		for f := range strings.SplitSeq(unmerged, "\x00") {
			if f == "" {
				continue
			}
			if contains(reused, f) {
				// rerere.autoupdate off: the file is resolved but not staged.
				if _, aerr := r.git(ctx, dir, "add", "--", f); aerr == nil {
					continue
				}
			}
			if r.unionAdditions(ctx, dir, f) {
				out.Unioned = appendNew(out.Unioned, f)
				unionedHere++
				continue
			}
			left = append(left, f)
		}
		resolved := len(reused) > 0 || unionedHere > 0
		if !resolved || len(left) > 0 || stop >= maxRebaseStops {
			return ports.RebaseOutcome{}, r.abortRebase(ctx, dir, err, left)
		}
		out.Reapplied = appendNew(out.Reapplied, reused...)
		_, err = r.git(ctx, dir, r.withIdentity(ctx, "rebase", "--continue")...)
		if err != nil && r.rebaseInProgress(ctx, dir) && r.nothingStaged(ctx, dir) {
			// The recorded resolution leaves this commit with no change of its own.
			_, err = r.git(ctx, dir, r.withIdentity(ctx, "rebase", "--skip")...)
		}
	}
	return out, nil
}

// unionAdditions resolves a conflicted file when every conflict in it is
// an insertion on both sides at the same place, with nothing of the base
// removed or changed (two new entries of a translation catalog, two new
// functions at the end of a script): both are kept, the rebased-onto side
// first. Any other conflict is left for a person. The file is staged when
// resolved.
func (r *Repo) unionAdditions(ctx context.Context, dir, file string) bool {
	stage := func(n string) (string, bool) {
		out, err := r.git(ctx, dir, "show", ":"+n+":"+file)
		return out, err == nil
	}
	base, okB := stage("1")
	ours, okO := stage("2")
	theirs, okT := stage("3")
	if !okB || !okO || !okT {
		return false // added on one side or deleted on the other: not an insertion conflict
	}
	tmp, err := os.MkdirTemp("", "barnraise-union-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(tmp)
	paths := map[string]string{"ours": ours, "base": base, "theirs": theirs}
	for n, c := range paths {
		if os.WriteFile(filepath.Join(tmp, n), []byte(c), 0o600) != nil {
			return false
		}
	}
	merged, _ := r.git(ctx, tmp, "merge-file", "-p", "--diff3", "-L", "ours", "-L", "base", "-L", "theirs", "ours", "base", "theirs")
	text, ok := unionInsertions(merged)
	if !ok {
		return false
	}
	if os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644) != nil {
		return false
	}
	_, err = r.git(ctx, dir, "add", "--", file)
	return err == nil
}

// unionInsertions resolves every conflict block of a diff3 merge that is
// mechanical (resolveBlock); false when a block is not, or when there is no
// conflict to resolve.
func unionInsertions(merged string) (string, bool) {
	text, resolved, left := resolveMechanical(merged)
	return text, resolved > 0 && left == 0
}

// resolveMechanical rewrites the conflict blocks of a diff3 (or zdiff3)
// text that need no judgement and keeps every other block as it was, so an
// agent only meets the conflicts that do. It returns the text and how many
// blocks it resolved and left.
func resolveMechanical(merged string) (text string, resolved, left int) {
	var b strings.Builder
	lines := strings.SplitAfter(merged, "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(l, "<<<<<<< ") {
			b.WriteString(l)
			continue
		}
		raw := []string{l}
		var ours, base, theirs []string
		part := &ours
		closed, hasBase := false, false
		for i++; i < len(lines); i++ {
			t := lines[i]
			raw = append(raw, t)
			switch {
			case strings.HasPrefix(t, "||||||| "):
				part, hasBase = &base, true
			case t == "=======\n" || t == "=======":
				part = &theirs
			case strings.HasPrefix(t, ">>>>>>> "):
				closed = true
			default:
				*part = append(*part, t)
			}
			if closed {
				break
			}
		}
		if !closed {
			return merged, 0, 1
		}
		if out, ok := resolveBlock(ours, base, theirs, hasBase); ok {
			resolved++
			b.WriteString(strings.Join(out, ""))
			continue
		}
		left++
		b.WriteString(strings.Join(raw, ""))
	}
	return b.String(), resolved, left
}

// resolveBlock resolves one conflict block when it is mechanical:
//   - both sides inserted lines where the base had none: both are kept, the
//     rebased-onto side first (two entries of a catalog, two functions);
//   - one side only added lines before or after the base, the other changed
//     the base: the added lines go around the other side's version;
//   - both sides appended an element at the same place of the same list
//     (enum Kind { A, B, C } + D and + E, a dictionary, an array, one side
//     wrapping its element onto a new line): both elements are kept, the
//     rebased-onto side first.
//
// Without the base (a two-way conflict) nothing is known: false.
func resolveBlock(ours, base, theirs []string, hasBase bool) ([]string, bool) {
	if !hasBase {
		return nil, false
	}
	if len(base) == 0 {
		return append(append([]string{}, ours...), theirs...), true
	}
	// The block as one text: a side that wrapped its new element onto a
	// line of its own is still an insertion at the same place.
	if text, ok := unionListAppend(strings.Join(base, ""), strings.Join(ours, ""), strings.Join(theirs, "")); ok {
		return strings.SplitAfter(text, "\n"), true
	}
	// One side only added whole lines before or after the base, untouched;
	// the other changed the base: git refuses only because the two touch
	// adjacent lines. The added lines go around the other side's version.
	if pre, post, ok := linesAround(base, ours); ok {
		return join(pre, theirs, post), true
	}
	if pre, post, ok := linesAround(base, theirs); ok {
		return join(pre, ours, post), true
	}
	return nil, false
}

// linesAround reports whether side is base with whole lines added before
// it, after it or both (and at least one added), and returns them.
func linesAround(base, side []string) (pre, post []string, ok bool) {
	if len(side) <= len(base) {
		return nil, nil, false
	}
	for i := 0; i+len(base) <= len(side); i++ {
		if slicesEqual(side[i:i+len(base)], base) {
			return side[:i], side[i+len(base):], true
		}
	}
	return nil, nil, false
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func join(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// unionListAppend merges one line where each side only inserted text at the
// same position of the base, and both insertions are list elements (they
// begin or end with a comma). Anything else is a change to judge.
func unionListAppend(base, ours, theirs string) (string, bool) {
	po, io, ok1 := insertion(base, ours)
	pt, it, ok2 := insertion(base, theirs)
	if !ok1 || !ok2 || po != pt || io == it {
		return "", false
	}
	listy := func(s string) bool {
		t := strings.TrimSpace(s)
		return strings.HasPrefix(t, ",") || strings.HasSuffix(t, ",")
	}
	if !listy(io) || !listy(it) {
		return "", false
	}
	return base[:po] + io + it + base[po:], true
}

// insertion reports where side inserted text into base and what, when side
// is base with exactly one run of text added and nothing removed. Both
// sides are read the same way (the longest common prefix), so the same
// place of two insertions compares equal.
func insertion(base, side string) (pos int, text string, ok bool) {
	if len(side) <= len(base) {
		return 0, "", false
	}
	p := 0
	for p < len(base) && base[p] == side[p] {
		p++
	}
	n := len(side) - len(base)
	if side[p+n:] != base[p:] {
		return 0, "", false
	}
	return p, side[p : p+n], true
}

// abortRebase aborts the rebase in progress and returns the conflict error.
func (r *Repo) abortRebase(ctx context.Context, dir string, cause error, files []string) error {
	if len(files) == 0 {
		out, _ := r.git(ctx, dir, "diff", "--name-only", "--diff-filter=U")
		files = strings.Fields(out)
	}
	if _, aerr := r.git(ctx, dir, "rebase", "--abort"); aerr != nil {
		return fmt.Errorf("%w (abort failed: %v): %v", ports.ErrConflict, aerr, cause)
	}
	if len(files) == 0 {
		return fmt.Errorf("%w: %v", ports.ErrConflict, cause)
	}
	return fmt.Errorf("%w: %s", ports.ErrConflict, strings.Join(files, ", "))
}

// nothingStaged reports whether the index of dir equals HEAD and nothing
// is left unmerged.
func (r *Repo) nothingStaged(ctx context.Context, dir string) bool {
	if out, _ := r.git(ctx, dir, "diff", "--name-only", "--diff-filter=U"); strings.TrimSpace(out) != "" {
		return false
	}
	_, err := r.git(ctx, dir, "diff", "--cached", "--quiet", "HEAD")
	return err == nil
}

// reusedFiles reads rerere's notices from a failed git invocation.
func reusedFiles(err error) []string {
	ce, ok := errors.AsType[*CmdError](err)
	if !ok {
		return nil
	}
	var files []string
	for _, m := range reusedRe.FindAllStringSubmatch(ce.Stderr+"\n"+ce.Stdout, -1) {
		files = appendNew(files, m[1])
	}
	return files
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func appendNew(list []string, more ...string) []string {
	for _, s := range more {
		if !contains(list, s) {
			list = append(list, s)
		}
	}
	return list
}

// recordResolutions lets rerere record what was resolved in dir while a
// merge or a rebase is still in progress there (an agent resolving a
// conflict and leaving the commit to Barnraise). git commit and rebase
// --continue record on their own; this covers the files staged before.
// It does nothing when rerere is off.
func (r *Repo) recordResolutions(ctx context.Context, dir string) {
	if !r.gitPathExists(ctx, dir, "MERGE_RR") {
		return
	}
	_, _ = r.git(ctx, dir, "rerere")
}

// gitPathExists reports whether the file name exists in dir's git directory.
func (r *Repo) gitPathExists(ctx context.Context, dir, name string) bool {
	out, err := r.git(ctx, dir, "rev-parse", "--git-path", name)
	if err != nil {
		return false
	}
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.dir(dir), path)
	}
	_, err = os.Stat(path)
	return err == nil
}

// CommonDir is the git directory every worktree of the repository shares
// (where rr-cache and info/attributes live).
func (r *Repo) CommonDir(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "", "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.root, path)
	}
	return filepath.Clean(path), nil
}
