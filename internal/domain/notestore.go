package domain

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"
)

// How notes are kept: for agents, not for people. One JSON object per line
// in .barnraise/memory/notes.jsonl, every field named for what it is. The
// file only grows: a new note, and every later version of one (a
// confirmation, a retirement), is a new line; the reader folds the lines of
// an id into one note. Appending only, and merging the file by union in
// git, two clusters writing at once never conflict: their lines both stay
// and fold. When old versions pile up, the writer rewrites the file folded.
//
// Notes written by hand as markdown in .barnraise/memories (the earlier
// format) are still read; the next write moves them into the file.

const (
	// NotesFile is the project's notes.
	NotesFile = ".barnraise/memory/notes.jsonl"
	// LegacyNotesDir held one markdown file per note.
	LegacyNotesDir = ".barnraise/memories"
)

// noteLine is one line of the notes file.
type noteLine struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Files     []string `json:"files,omitempty"`
	Areas     []string `json:"areas,omitempty"`
	Sources   []string `json:"learned_by,omitempty"`
	Confirmed int      `json:"confirmed_by_items"`
	Status    string   `json:"status"`
	Updated   string   `json:"updated"`
	ReviewBy  string   `json:"review_by,omitempty"`
}

// NoteLine renders a note as one line of the notes file (with its newline).
func NoteLine(n *Note) string {
	l := noteLine{ID: n.ID, Title: n.Title, Body: n.Body, Files: n.Files, Areas: n.Areas, Sources: n.Sources,
		Confirmed: max(n.Confirmed, 1), Status: def(n.Status, "active")}
	if !n.Updated.IsZero() {
		l.Updated = n.Updated.UTC().Format(time.RFC3339)
	}
	if !n.ReviewBy.IsZero() {
		l.ReviewBy = n.ReviewBy.UTC().Format("2006-01-02")
	}
	b, _ := json.Marshal(l)
	return string(b) + "\n"
}

func def(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// ParseNotesFile folds the lines of a notes file into notes, by id: the
// latest line gives the text and the status; files, areas and the items
// that learned it are the union of every line; confirmations the most any
// line counted. Lines that do not parse are skipped. It also returns how
// many lines the file has.
func ParseNotesFile(src string) ([]*Note, int) {
	byID := map[string]*Note{}
	var order []string
	lines := 0
	for raw := range strings.SplitSeq(src, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		lines++
		var l noteLine
		if json.Unmarshal([]byte(raw), &l) != nil || l.ID == "" {
			continue
		}
		upd, _ := time.Parse(time.RFC3339, l.Updated)
		rev, _ := time.Parse("2006-01-02", l.ReviewBy)
		cur := byID[l.ID]
		if cur == nil {
			cur = &Note{ID: l.ID, Path: NotesFile + "#" + l.ID}
			byID[l.ID] = cur
			order = append(order, l.ID)
		}
		if cur.Title == "" || !upd.Before(cur.Updated) {
			cur.Title, cur.Body, cur.Status, cur.Updated = l.Title, l.Body, def(l.Status, "active"), upd
			if !rev.IsZero() {
				cur.ReviewBy = rev
			}
		}
		cur.Files = dedupe(append(cur.Files, l.Files...))
		cur.Areas = dedupe(append(cur.Areas, l.Areas...))
		cur.Sources = dedupe(append(cur.Sources, l.Sources...))
		cur.Confirmed = max(cur.Confirmed, l.Confirmed, 1)
	}
	out := make([]*Note, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, lines
}

// NewNoteID names a new note: a hash of its title and the item that
// learned it, so two clusters adding notes at once never pick the same id.
func NewNoteID(title, itemID string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(title)) + "\x00" + itemID))
	return fmt.Sprintf("M-%06x", h.Sum32()&0xffffff)
}

// RenderNotesFile writes notes folded, one line each, sorted by id.
func RenderNotesFile(notes []*Note) string {
	sorted := append([]*Note(nil), notes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	var b strings.Builder
	for _, n := range sorted {
		b.WriteString(NoteLine(n))
	}
	return b.String()
}

// NormalizeNoteID accepts "m-1a2b3c" or "M-1A2B3C" and returns "M-1a2b3c".
func NormalizeNoteID(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 2 && strings.EqualFold(s[:2], "M-") {
		return "M-" + strings.ToLower(s[2:])
	}
	return s
}
