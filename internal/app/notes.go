package app

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// The project's notes (domain/note.go): proposed by agents with the note
// tool, kept on the item, written to .barnraise/memories when the item is
// integrated, and given to the next agents whose items touch the same files
// or areas. They are read from main itself, so every machine and every
// cluster on the repository gives agents the same notes.

const (
	// notesLimit bounds the active notes; past it the least confirmed,
	// oldest ones are retired (their files stay, marked retired).
	notesLimit = 60
	// notesInPrompt and notesPromptChars bound what one prompt gets.
	notesInPrompt    = 4
	notesPromptChars = 2400
	// noteExcerpt is how much of a note's body a prompt carries; the whole
	// note is one file read away.
	noteExcerpt = 320
	// A new note is reviewed after noteFirstReview unless items confirm it;
	// each confirmation pushes the date by noteConfirmReview.
	noteFirstReview   = 60 * 24 * time.Hour
	noteConfirmReview = 120 * 24 * time.Hour
)

// RecordNote keeps a note an agent proposes on the item it works on.
func (s *Service) RecordNote(ctx context.Context, project string, a Actor, itemID string, np domain.NoteProposal) (*domain.Item, error) {
	p, err := s.Project(project)
	if err != nil {
		return nil, err
	}
	if err := a.Require(ScopeJournal, p.Name); err != nil {
		return nil, err
	}
	if itemID == "" {
		itemID = a.ItemID
	}
	id, err := domain.NormalizeItemID(itemID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	np, err = domain.NormalizeNote(np)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	np.By, np.At = actorName(a), s.d.Clock.Now().UTC()
	return s.mutateItem(ctx, p, id, domain.EvItemUpdated, actorName(a), func(it *domain.Item) error {
		if it.Status.Terminal() {
			return fmt.Errorf("%w: %s is %s: a note lands with an item's work", ErrConflict, it.ID, it.Status)
		}
		for i, cur := range it.Notes {
			n := &domain.Note{Title: cur.Title, Body: cur.Body, Files: cur.Files, Areas: cur.Areas}
			if n.SameNote(np) {
				it.Notes[i] = np // the newer wording of the same note
				return nil
			}
		}
		if len(it.Notes) >= domain.NotesPerItem {
			return fmt.Errorf("%w: an item keeps at most %d notes; keep the ones the next agent most needs", ErrInvalid, domain.NotesPerItem)
		}
		it.Notes = append(it.Notes, np)
		return nil
	}, domain.Payload{Note: "note proposed: " + np.Title})
}

// notesCache keeps the notes read at one revision of main.
type notesCache struct {
	mu   sync.Mutex
	rev  map[string]string // project -> revision read
	list map[string][]*domain.Note
}

var readNotes = &notesCache{rev: map[string]string{}, list: map[string][]*domain.Note{}}

// notesAt reads the notes at a revision, from git itself.
func (s *Service) notesAt(ctx context.Context, p *Project, rev string) []*domain.Note {
	g := p.Ports().Git
	if g == nil || rev == "" {
		return nil
	}
	key := p.Name
	readNotes.mu.Lock()
	if readNotes.rev[key] == rev {
		out := readNotes.list[key]
		readNotes.mu.Unlock()
		return out
	}
	readNotes.mu.Unlock()
	files, err := g.ListFiles(ctx, rev, domain.NotesDir)
	if err != nil {
		return nil
	}
	var out []*domain.Note
	for _, f := range files {
		if !strings.HasSuffix(f, ".md") || strings.EqualFold(path.Base(f), "README.md") {
			continue
		}
		b, err := g.Show(ctx, rev, f)
		if err != nil {
			continue
		}
		out = append(out, domain.ParseNote(f, string(b)))
	}
	readNotes.mu.Lock()
	readNotes.rev[key], readNotes.list[key] = rev, out
	readNotes.mu.Unlock()
	return out
}

// notesPrompt is the prompt part with the notes that concern an item.
func (s *Service) notesPrompt(ctx context.Context, p *Project, it *domain.Item) string {
	g := p.Ports().Git
	if g == nil {
		return ""
	}
	main, err := g.MainHead(ctx)
	if err != nil {
		return ""
	}
	notes := s.notesAt(ctx, p, main)
	if len(notes) == 0 {
		return ""
	}
	files := append(append([]string(nil), it.Anchors.Files...), it.FilesTouched...)
	files = append(files, domain.PredictedFiles(it)...)
	areas := append([]string{it.Area}, it.Anchors.Areas...)
	text := it.Title + " " + it.Body
	for _, c := range it.Criteria {
		text += " " + c.Text
	}
	q := domain.NoteQuery{Files: domain.Dedupe(files), Areas: areas, Text: text, Now: s.d.Clock.Now(), Limit: notesInPrompt}
	if fg := s.fileGraph(p); fg != nil {
		q.Neighbors = func(f string) []string { return fg.FileNeighbors(f, 8) }
	}
	picked := domain.RankNotes(notes, q)
	if len(picked) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Notes from the project's memory about these files\n")
	for _, n := range picked {
		body := strings.Join(strings.Fields(n.Body), " ")
		if r := []rune(body); len(r) > noteExcerpt {
			body = string(r[:noteExcerpt]) + "… (whole note: " + n.Path + ")"
		}
		entry := fmt.Sprintf("- %s: %s\n", n.Title, body)
		if b.Len()+len(entry) > notesPromptChars {
			break
		}
		b.WriteString(entry)
	}
	b.WriteString("If one is wrong or outdated, say so in your delivery's concerns; if you learn something the next agent on these files would need, record it with the note tool.\n")
	return b.String()
}

// writeNotes writes the notes an item proposed into the integration
// worktree: a new file each, or one more confirmation of a note that says
// the same thing. Past notesLimit active notes, the weakest retire.
func (s *Service) writeNotes(ctx context.Context, p *Project, it *domain.Item, dir string) error {
	if len(it.Notes) == 0 {
		return nil
	}
	root := filepath.Join(dir, domain.NotesDir)
	entries, _ := os.ReadDir(root)
	var notes []*domain.Note
	highest := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.EqualFold(e.Name(), "README.md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		n := domain.ParseNote(path.Join(domain.NotesDir, e.Name()), string(b))
		if v, err := strconv.Atoi(strings.TrimPrefix(n.ID, "M-")); err == nil && v > highest {
			highest = v
		}
		notes = append(notes, n)
	}
	now := s.d.Clock.Now().UTC()
	changed := map[*domain.Note]bool{}
	for _, np := range it.Notes {
		var same *domain.Note
		for _, n := range notes {
			if n.Status != "retired" && n.SameNote(np) {
				same = n
				break
			}
		}
		if same != nil {
			if slices.Contains(same.Sources, it.ID) {
				continue // written by an earlier attempt to integrate this item
			}
			same.Confirmed++
			same.Sources = append(same.Sources, it.ID)
			same.Files = domain.Dedupe(append(same.Files, np.Files...))
			same.Areas = domain.Dedupe(append(same.Areas, np.Areas...))
			same.Updated, same.ReviewBy = now, now.Add(noteConfirmReview)
			changed[same] = true
			continue
		}
		highest++
		n := &domain.Note{ID: fmt.Sprintf("M-%d", highest), Title: np.Title, Body: np.Body, Files: np.Files, Areas: np.Areas,
			Sources: []string{it.ID}, Confirmed: 1, Status: "active", Updated: now, ReviewBy: now.Add(noteFirstReview)}
		n.Path = path.Join(domain.NotesDir, fmt.Sprintf("%s-%s.md", n.ID, domain.NoteSlug(n.Title)))
		notes = append(notes, n)
		changed[n] = true
	}
	// Past the limit, the least confirmed and oldest active notes retire.
	var active []*domain.Note
	for _, n := range notes {
		if n.Active(now) {
			active = append(active, n)
		}
	}
	if extra := len(active) - notesLimit; extra > 0 {
		sort.Slice(active, func(i, j int) bool {
			if active[i].Confirmed != active[j].Confirmed {
				return active[i].Confirmed < active[j].Confirmed
			}
			return active[i].Updated.Before(active[j].Updated)
		})
		for _, n := range active[:extra] {
			n.Status = "retired"
			changed[n] = true
		}
	}
	if len(changed) == 0 {
		return nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	var titles []string
	for n := range changed {
		if err := os.WriteFile(filepath.Join(dir, n.Path), []byte(domain.RenderNote(n)), 0o644); err != nil {
			return err
		}
		titles = append(titles, n.ID)
	}
	sort.Strings(titles)
	if _, _, err := p.Ports().Git.CommitAll(ctx, dir, it.ID+": notes "+strings.Join(titles, ", ")); err != nil {
		return err
	}
	s.d.Log.Info("notes written to the project's memory", "project", p.Name, "item", it.ID, "notes", strings.Join(titles, ","))
	return nil
}

// fileGraph is the project's code graph between files, nil when the
// knowledge index has none.
func (s *Service) fileGraph(p *Project) domain.FileGraph {
	scoped, ok := s.d.Knowledge.(interface {
		GraphFor(project string) domain.CallGraph
	})
	if !ok || s.d.Knowledge == nil {
		return nil
	}
	fg, _ := scoped.GraphFor(p.Name).(domain.FileGraph)
	return fg
}
