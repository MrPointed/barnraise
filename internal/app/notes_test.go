package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
	"github.com/leandrodaf/barnraise/internal/testkit"
)

const fontsNote = "---\nid: M-4\ntype: memory\ntitle: Pixel fonts need two imports on a fresh checkout\nfiles: [art/font]\nsources: [I-90]\nconfirmed: 1\n---\n\n" +
	"# Pixel fonts need two imports on a fresh checkout\n\nThe first headless import loads the fnt before importing it; run the import twice.\n"

// A note an agent records stays on its item; the same note again replaces
// it, a fourth is refused, a note about the item only is refused.
func TestAgentsRecordNotesOnTheirItem(t *testing.T) {
	e := newEnv(t)
	it := e.create(NewItem{Title: "Fit the icons", Kind: "simple", Criteria: crit(ears), Priority: "P1"})
	a := agent("implementer", it.ID, "implement")
	note := func(title string) domain.NoteProposal {
		return domain.NoteProposal{Title: title, Body: "PixelUI.whole never shrank a sprite bigger than its room; it now divides by whole steps.", Files: []string{"pixel_ui.gd"}}
	}
	if _, err := e.svc.RecordNote(e.ctx, "demo", a, it.ID, note("PixelUI.whole shrinks oversized sprites by whole steps")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RecordNote(e.ctx, "demo", a, it.ID, note("PixelUI.whole shrinks oversized sprites by whole steps now")); err != nil {
		t.Fatal(err)
	}
	if got := e.item(it.ID).Notes; len(got) != 1 || got[0].By == "" {
		t.Fatalf("the same note twice is one note: %+v", got)
	}
	for _, title := range []string{"Second distinct fact about the icon cells", "Third distinct fact about headless captures"} {
		n := note(title)
		n.Body = map[string]string{
			"Second distinct fact about the icon cells":   "Row icons share one cell scaled by the tallest drawing, bottom-aligned on a base line.",
			"Third distinct fact about headless captures": "Captures need Xvfb on the machine; shot.sh starts it inside the sandbox on a TCP display.",
		}[title]
		if _, err := e.svc.RecordNote(e.ctx, "demo", a, it.ID, n); err != nil {
			t.Fatal(err)
		}
	}
	extra := note("Locale strings live in locale/pt_BR.po")
	extra.Body = "Portuguese texts are translated through msgfmt-checked gettext catalogs, never hard-coded in scripts."
	extra.Files = []string{"locale/pt_BR.po"}
	if _, err := e.svc.RecordNote(e.ctx, "demo", a, it.ID, extra); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a fourth note: %v", err)
	}
	bad := note("About I-7 only, which no one else needs")
	if _, err := e.svc.RecordNote(e.ctx, "demo", a, it.ID, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a note naming an item: %v", err)
	}
}

// At integration a note confirms the one on main that says the same thing,
// and a new note gets the next id; the next item touching those files gets
// both in its prompt, read from main.
func TestNotesLandWithTheWorkAndReachTheNextAgent(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.go": "a\n", ".barnraise/memories/M-4-pixel-fonts.md": fontsNote}))
	it := e.create(NewItem{Title: "Change a.go", Kind: "simple", Criteria: crit(ears), Priority: "P1"})
	e.mutate(it.ID, func(x *domain.Item) {
		x.Notes = []domain.NoteProposal{
			{Title: "Pixel fonts need two imports on a fresh checkout!", Body: "Seen again: import twice.", Files: []string{"art/font"}},
			{Title: "a.go keeps its helpers at the bottom", Body: "Helpers of a.go live after the exported functions; add new ones there.", Files: []string{"a.go"}},
		}
	})
	dir := e.workspace(it.ID, nil)
	if err := e.svc.writeNotes(e.ctx, e.p, e.item(it.ID), dir); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read(".barnraise/memories/M-4-pixel-fonts.md"); !strings.Contains(got, "confirmed: 2") || !strings.Contains(got, it.ID) {
		t.Fatalf("the same note confirms the existing one:\n%s", got)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".barnraise/memories/M-5-*.md"))
	if len(matches) != 1 || !strings.Contains(read(strings.TrimPrefix(matches[0], dir+"/")), "Helpers of a.go") {
		t.Fatalf("a new note gets M-5: %v", matches)
	}
	if out := testkit.RunGit(t, dir, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Fatalf("the notes are committed: %s", out)
	}
	// Writing again (a second attempt at integration) adds nothing.
	if err := e.svc.writeNotes(e.ctx, e.p, e.item(it.ID), dir); err != nil || strings.Count(read(".barnraise/memories/M-4-pixel-fonts.md"), it.ID) != 1 {
		t.Fatalf("a retried integration confirms once: %v", err)
	}
	// Once on main, the next item on a.go hears it.
	testkit.RunGit(t, dir, "push", "-q", "origin", "HEAD:main")
	next := e.create(NewItem{Title: "More on a.go", Kind: "simple", Criteria: crit(ears), Priority: "P1", Anchors: domain.Anchors{Files: []string{"a.go"}}})
	prompt := e.svc.notesPrompt(e.ctx, e.p, e.item(next.ID), "implementer-m1-1", "implement")
	if !strings.Contains(prompt, "a.go keeps its helpers at the bottom") || strings.Contains(prompt, "Pixel fonts") || !strings.Contains(prompt, "rate_notes") {
		t.Fatalf("the prompt has the notes about a.go only:\n%s", prompt)
	}
	// The retrieval is recorded with its trace.
	rs := e.p.Snapshot().RetrievalsOf(next.ID)
	if len(rs) != 1 || len(rs[0].Hits) != 1 || !rs[0].Hits[0].Picked || strings.Join(rs[0].Hits[0].Path, ">") != "file:a.go>note:M-5" {
		t.Fatalf("retrievals %+v", rs)
	}
	// The agent rates it; a note it was not given is refused.
	a := agent("implementer", next.ID, "implement")
	if n, err := e.svc.RateNotes(e.ctx, "demo", a, next.ID, []NoteVerdict{{NoteID: "M-5", Useful: true, Why: "kept the helpers in place"}}); err != nil || n != 1 {
		t.Fatalf("rate: %d %v", n, err)
	}
	if n, _ := e.svc.RateNotes(e.ctx, "demo", a, next.ID, []NoteVerdict{{NoteID: "M-5", Useful: false}}); n != 0 {
		t.Fatal("a note is rated once per prompt")
	}
	if _, err := e.svc.RateNotes(e.ctx, "demo", a, next.ID, []NoteVerdict{{NoteID: "M-4", Useful: true}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rating a note not given: %v", err)
	}
	st := e.p.Snapshot().NoteStats["M-5"]
	if st == nil || st.Useful != 1 || st.Picked != 1 || st.Paths["file:a.go"] != 1 {
		t.Fatalf("stat %+v", st)
	}
	if got := e.p.Snapshot().RetrievalsOf(next.ID)[0].Hits[0].Rating; got != "useful" {
		t.Fatalf("the retrieval shows the verdict: %q", got)
	}
	v, err := e.svc.Knowledge(e.ctx, "demo", owner(), "")
	if err != nil || len(v.Notes) != 2 || len(v.Retrievals) != 1 {
		t.Fatalf("knowledge view %+v %v", v, err)
	}
	// Found unhelpful again and again, it retires and stops being given.
	for i := range 3 {
		other := e.create(NewItem{Title: "Again a.go " + string(rune('a'+i)), Kind: "simple", Criteria: crit(ears), Priority: "P1", Anchors: domain.Anchors{Files: []string{"a.go"}}})
		e.svc.notesPrompt(e.ctx, e.p, e.item(other.ID), "implementer-m1-1", "implement")
		if _, err := e.svc.RateNotes(e.ctx, "demo", agent("implementer", other.ID, "implement"), other.ID, []NoteVerdict{{NoteID: "M-5", Useful: false}}); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.holdHousekeeping(e.ctx, e.p)
	e.svc.sweepNotes(e.ctx, e.p, e.clock.Now())
	if st := e.p.Snapshot().NoteStats["M-5"]; !st.Retired || st.RetiredWhy != "agents found it unhelpful" {
		t.Fatalf("stat after the sweep %+v", st)
	}
	if prompt := e.svc.notesPrompt(e.ctx, e.p, e.item(next.ID), "", ""); strings.Contains(prompt, "M-5") {
		t.Fatalf("a retired note is no longer given:\n%s", prompt)
	}
	// The next integration writes the retirement into the file, for the
	// clusters that do not share this state.
	wt := e.workspace(next.ID, nil)
	if err := e.svc.writeNotes(e.ctx, e.p, e.item(next.ID), wt); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(wt, ".barnraise/memories/M-5-*.md"))
	if len(files) != 1 {
		t.Fatalf("M-5 file: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); !strings.Contains(string(b), "status: retired") {
		t.Fatalf("the file says retired:\n%s", b)
	}
}

func TestNoteFilesRoundTrip(t *testing.T) {
	n := domain.ParseNote(".barnraise/memories/M-4-pixel-fonts.md", fontsNote)
	if n.ID != "M-4" || n.Confirmed != 1 || n.Title != "Pixel fonts need two imports on a fresh checkout" || strings.HasPrefix(n.Body, "#") {
		t.Fatalf("parsed %+v", n)
	}
	again := domain.ParseNote(n.Path, domain.RenderNote(n))
	if again.Title != n.Title || again.Body != n.Body || strings.Join(again.Files, ",") != "art/font" {
		t.Fatalf("round trip %+v", again)
	}
	plain := domain.ParseNote(".barnraise/memories/M-9-hand-written.md", "# Written by hand\n\nPeople can write notes too.\n")
	if plain.ID != "M-9" || plain.Title != "Written by hand" || plain.Body != "People can write notes too." {
		t.Fatalf("hand-written %+v", plain)
	}
}

// Lessons that teach nothing about the work are not learned, and those
// learned before are dropped by the housekeeping.
func TestLessonsThatTeachNothingAreDropped(t *testing.T) {
	e := newEnv(t)
	for _, l := range []*domain.Lesson{
		{ID: "L-00000001", Step: "integrate", Reason: "merge queue: rebase on main conflicts: bastion.gd", Count: 22, Version: 1},
		{ID: "L-00000002", Step: "review", Reason: "the test asserts nothing about the icons", Count: 2, Version: 1},
	} {
		e.p.mu.Lock()
		_, _ = e.svc.emitLocked(e.ctx, e.p, domain.EvLessonLearned, l.ID, "barnraise", domain.Payload{Lesson: l})
		e.p.mu.Unlock()
	}
	e.svc.holdHousekeeping(e.ctx, e.p)
	e.svc.pruneLessons(e.ctx, e.p, e.clock.Now())
	got := e.p.Snapshot().Lessons
	if _, ok := got["L-00000001"]; ok || got["L-00000002"] == nil {
		t.Fatalf("lessons left: %v", got)
	}
}
