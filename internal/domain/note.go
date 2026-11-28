package domain

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// The project's notes: what agents learned that the next agent on the same
// files would otherwise find out again (a gotcha of the engine, the command
// that works, a constraint nobody wrote down). Notes live in the repository
// (.barnraise/memories), so every machine and every cluster on it reads
// them, and people can read, edit or delete them. An agent proposes one with
// the note tool; it lands with the item's work, once the item is integrated,
// so only notes from work that passed review and checks are kept. A note
// that says what another already says confirms it instead.

// NotesDir is where the notes live in the repository.
const NotesDir = ".barnraise/memories"

// Bounds of a note: short enough to sit in a prompt beside others.
const (
	NoteTitleMax = 100
	NoteBodyMax  = 900
	noteFilesMax = 8
	noteAreasMax = 4
	// NotesPerItem bounds the notes one item may propose.
	NotesPerItem = 3
)

// NoteProposal is a note an agent proposed during an item.
type NoteProposal struct {
	Title string    `json:"title"`
	Body  string    `json:"body"`
	Files []string  `json:"files,omitempty"`
	Areas []string  `json:"areas,omitempty"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at,omitzero"`
}

// Note is one note of the project's memory.
type Note struct {
	ID    string // M-12
	Path  string // .barnraise/memories/M-12-godot-fonts-import-twice.md
	Title string
	Body  string
	Files []string
	Areas []string
	// Sources are the items that proposed or confirmed it.
	Sources []string
	// Confirmed counts the items that found the same thing.
	Confirmed int
	Status    string // active (default) or retired
	Updated   time.Time
	ReviewBy  time.Time
}

// Active reports whether the note is still given to agents at now: not
// retired, and not past its review date unless items kept confirming it.
func (n *Note) Active(now time.Time) bool {
	if strings.EqualFold(n.Status, "retired") {
		return false
	}
	return n.ReviewBy.IsZero() || now.Before(n.ReviewBy) || n.Confirmed >= 3
}

var (
	itemRefRe    = regexp.MustCompile(`\bI-\d+\b`)
	whitespaceRe = regexp.MustCompile(`[ \t]+`)
)

// NormalizeNote checks and tidies a proposed note. A note is about the
// project, not about one item: it must stand on its own.
func NormalizeNote(np NoteProposal) (NoteProposal, error) {
	np.Title = strings.TrimSpace(whitespaceRe.ReplaceAllString(SanitizeExternal(np.Title), " "))
	np.Body = strings.TrimSpace(SanitizeExternal(np.Body))
	np.Title = strings.TrimRight(np.Title, ".")
	switch {
	case utf8.RuneCountInString(np.Title) < 8:
		return np, errors.New("a note needs a title that says what it is about (8 characters or more)")
	case utf8.RuneCountInString(np.Title) > NoteTitleMax:
		return np, fmt.Errorf("a note's title is one line of at most %d characters", NoteTitleMax)
	case utf8.RuneCountInString(np.Body) < 30:
		return np, errors.New("a note needs a body: the fact, and what to do about it (30 characters or more)")
	case utf8.RuneCountInString(np.Body) > NoteBodyMax:
		return np, fmt.Errorf("a note's body is at most %d characters: keep the fact and what to do, not the story", NoteBodyMax)
	case len(itemRefRe.FindAllString(np.Title+" "+np.Body, -1)) > 0:
		return np, errors.New("a note is about the project, not about one item: leave item ids out and say what holds for anyone touching these files")
	}
	var files []string
	for _, f := range np.Files {
		f = strings.Trim(strings.TrimSpace(f), "/")
		if f == "" || strings.Contains(f, "..") {
			continue
		}
		files = append(files, f)
	}
	np.Files = dedupe(files)
	if len(np.Files) > noteFilesMax {
		return np, fmt.Errorf("a note concerns at most %d files or folders: name the folder", noteFilesMax)
	}
	var areas []string
	for _, a := range np.Areas {
		if a = AreaName(strings.TrimSpace(a)); a != "" && a != "general" {
			areas = append(areas, a)
		}
	}
	np.Areas = dedupe(areas)
	if len(np.Areas) > noteAreasMax {
		np.Areas = np.Areas[:noteAreasMax]
	}
	if len(np.Files) == 0 && len(np.Areas) == 0 {
		return np, errors.New("a note names the files or folders it concerns (files), or its area: that is how the next agent on them gets it")
	}
	return np, nil
}

// noteWords are the words that carry a note's meaning.
func noteWords(s string) map[string]bool { return reasonWords(s) }

func jaccard(a, b map[string]bool) float64 {
	inter := 0
	for w := range a {
		if b[w] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// SameNote reports whether a proposal says what a note already says: close
// titles, or close texts about the same places.
func (n *Note) SameNote(np NoteProposal) bool {
	if jaccard(noteWords(n.Title), noteWords(np.Title)) >= 0.7 {
		return true
	}
	if jaccard(noteWords(n.Title+" "+n.Body), noteWords(np.Title+" "+np.Body)) < 0.45 {
		return false
	}
	places := func(files, areas []string) []string {
		return append(append([]string(nil), files...), areas...)
	}
	a, b := places(n.Files, n.Areas), places(np.Files, np.Areas)
	return len(a) == 0 || len(b) == 0 || placesMeet(n.Files, np.Files) || overlap(n.Areas, np.Areas)
}

// fileMatches reports whether a note's file (a path, a folder or a glob)
// concerns a file an item touches.
func fileMatches(pattern, file string) bool {
	pattern = strings.Trim(pattern, "/")
	switch {
	case pattern == file:
		return true
	case strings.ContainsAny(pattern, "*?["):
		return MatchGlob(pattern, file)
	default:
		return strings.HasPrefix(file, pattern+"/")
	}
}

func placesMeet(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if fileMatches(x, y) || fileMatches(y, x) {
				return true
			}
		}
	}
	return false
}

// RelevantNotes picks the few active notes that concern an item, for its
// prompt. Precision over recall: a prompt is not a place for everything
// the project knows, so a note must concern the item's files (the note's
// path, folder or glob covers a file the item touches or is anchored to),
// or its area and its subject (the words of the item's title and text)
// together. An area alone says too little. The most relevant first, at
// most limit; confirmations break ties, so what several items found
// comes before what one found.
func RelevantNotes(notes []*Note, files, areas []string, text string, now time.Time, limit int) []*Note {
	if limit <= 0 {
		return nil
	}
	var areaNames []string
	for _, a := range areas {
		if a = AreaName(a); a != "" && a != "general" {
			areaNames = append(areaNames, a)
		}
	}
	words := noteWords(text)
	type scored struct {
		n     *Note
		score float64
	}
	var out []scored
	for _, n := range notes {
		if !n.Active(now) {
			continue
		}
		fileHits := 0
		for _, p := range n.Files {
			for _, f := range files {
				if fileMatches(p, f) {
					fileHits++
					break
				}
			}
		}
		areaHit := false
		for _, a := range n.Areas {
			if contains(areaNames, a) {
				areaHit = true
			}
		}
		subject := jaccard(noteWords(n.Title+" "+n.Body), words)
		switch {
		case fileHits > 0:
		case areaHit && subject >= 0.06:
		default:
			continue
		}
		score := 3*float64(min(fileHits, 3)) + 10*subject + 0.5*float64(min(n.Confirmed, 6))
		if areaHit {
			score++
		}
		out = append(out, scored{n, score})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if !a.n.Updated.Equal(b.n.Updated) {
			return a.n.Updated.After(b.n.Updated)
		}
		return a.n.ID < b.n.ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	res := make([]*Note, len(out))
	for i, s := range out {
		res[i] = s.n
	}
	return res
}

// NoteSlug is the file-name part of a note's title.
func NoteSlug(title string) string { return Slug(title, 48) }

// The note file: a front matter of simple "key: value" and "key: [a, b]"
// lines (or a "- item" list under a key), then "# Title" and the body. A
// file written by hand without front matter is a note whose first line is
// its title. The reader takes what it knows and ignores the rest.

var noteIDRe = regexp.MustCompile(`^M-(\d+)`)

// NoteID is the id a note's file name gives ("M-12-fonts.md" -> "M-12").
func NoteID(name string) string {
	if m := noteIDRe.FindStringSubmatch(name); m != nil {
		return "M-" + m[1]
	}
	return ""
}

func frontValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		v = v[1 : len(v)-1]
	}
	return strings.TrimSpace(v)
}

func frontList(v string) []string {
	v = strings.TrimSpace(v)
	v = strings.TrimSuffix(strings.TrimPrefix(v, "["), "]")
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = frontValue(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ParseNote reads a note file at rel (its path in the repository).
func ParseNote(rel, src string) *Note {
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r\n", "\n")
	n := &Note{Path: rel, Status: "active"}
	body := src
	if rest, ok := strings.CutPrefix(src, "---\n"); ok {
		if head, tail, ok := strings.Cut(rest, "\n---"); ok {
			body = strings.TrimPrefix(strings.TrimPrefix(tail, "-"), "\n")
			key := ""
			for _, line := range strings.Split(head, "\n") {
				if item, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok && key != "" {
					v := frontValue(item)
					switch key {
					case "files":
						n.Files = append(n.Files, v)
					case "areas":
						n.Areas = append(n.Areas, v)
					case "sources":
						n.Sources = append(n.Sources, v)
					}
					continue
				}
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				key = strings.TrimSpace(k)
				switch key {
				case "id":
					n.ID = frontValue(v)
				case "title":
					n.Title = frontValue(v)
				case "status":
					if s := frontValue(v); s != "" {
						n.Status = s
					}
				case "files":
					n.Files = frontList(v)
				case "areas":
					n.Areas = frontList(v)
				case "sources":
					n.Sources = frontList(v)
				case "confirmed":
					fmt.Sscan(frontValue(v), &n.Confirmed)
				case "updated_at":
					n.Updated, _ = time.Parse("2006-01-02", frontValue(v))
				case "review_by":
					n.ReviewBy, _ = time.Parse("2006-01-02", frontValue(v))
				}
			}
		}
	}
	body = strings.TrimSpace(body)
	first, rest, _ := strings.Cut(body, "\n")
	heading := strings.TrimSpace(strings.TrimLeft(first, "#"))
	switch {
	case n.Title == "":
		n.Title, body = heading, strings.TrimSpace(rest)
	case strings.HasPrefix(first, "#") && heading == n.Title:
		body = strings.TrimSpace(rest)
	}
	n.Body = body
	if n.ID == "" {
		n.ID = NoteID(path.Base(rel))
	}
	if n.Confirmed < 1 {
		n.Confirmed = 1
	}
	return n
}

func quoteFront(v string) string {
	if v == "" || strings.ContainsAny(v, ":#[]{},&*!|>'\"%@`") || strings.TrimSpace(v) != v {
		return `"` + strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), `"`, `'`) + `"`
	}
	return v
}

func listFront(vs []string) string {
	q := make([]string, len(vs))
	for i, v := range vs {
		q[i] = quoteFront(v)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// RenderNote writes a note file.
func RenderNote(n *Note) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %s\ntype: memory\ntitle: %s\n", n.ID, quoteFront(n.Title))
	if n.Status != "" && n.Status != "active" {
		fmt.Fprintf(&b, "status: %s\n", n.Status)
	}
	if len(n.Areas) > 0 {
		fmt.Fprintf(&b, "areas: %s\n", listFront(n.Areas))
	}
	if len(n.Files) > 0 {
		fmt.Fprintf(&b, "files: %s\n", listFront(n.Files))
	}
	if len(n.Sources) > 0 {
		fmt.Fprintf(&b, "sources: %s\n", listFront(n.Sources))
	}
	fmt.Fprintf(&b, "confirmed: %d\n", max(n.Confirmed, 1))
	if !n.Updated.IsZero() {
		fmt.Fprintf(&b, "updated_at: %s\n", n.Updated.UTC().Format("2006-01-02"))
	}
	if !n.ReviewBy.IsZero() {
		fmt.Fprintf(&b, "review_by: %s\n", n.ReviewBy.UTC().Format("2006-01-02"))
	}
	b.WriteString("---\n\n# " + n.Title + "\n\n" + strings.TrimSpace(n.Body) + "\n")
	return b.String()
}
