package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	store := func() map[string]*domain.Note {
		notes, _ := domain.ParseNotesFile(read(domain.NotesFile))
		out := map[string]*domain.Note{}
		for _, n := range notes {
			out[n.ID] = n
		}
		return out
	}
	notes := store()
	if n := notes["M-4"]; n == nil || n.Confirmed != 2 || !slices.Contains(n.Sources, it.ID) {
		t.Fatalf("the same note confirms the markdown one, now in the file: %+v", n)
	}
	newID := domain.NewNoteID("a.go keeps its helpers at the bottom", it.ID)
	if n := notes[newID]; n == nil || !strings.Contains(n.Body, "Helpers of a.go") {
		t.Fatalf("a new note gets its own id %s: %v", newID, notes)
	}
	if _, err := os.Stat(filepath.Join(dir, ".barnraise/memories/M-4-pixel-fonts.md")); !os.IsNotExist(err) {
		t.Fatal("the markdown note moved into the file")
	}
	for _, line := range strings.Split(strings.TrimSpace(read(domain.NotesFile)), "\n") {
		if !strings.HasPrefix(line, "{") || !strings.Contains(line, `"learned_by"`) {
			t.Fatalf("one JSON object per line: %q", line)
		}
	}
	if out := testkit.RunGit(t, dir, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Fatalf("the notes are committed: %s", out)
	}
	// Writing again (a second attempt at integration) adds nothing.
	before := read(domain.NotesFile)
	if err := e.svc.writeNotes(e.ctx, e.p, e.item(it.ID), dir); err != nil || read(domain.NotesFile) != before {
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
	if len(rs) != 1 || len(rs[0].Hits) != 1 || !rs[0].Hits[0].Picked || strings.Join(rs[0].Hits[0].Path, ">") != "file:a.go>note:"+newID {
		t.Fatalf("retrievals %+v", rs)
	}
	// The agent rates it; a note it was not given is refused. Until it rates
	// what it was given, its delivery is refused.
	a := agent("implementer", next.ID, "implement")
	e.mutate(next.ID, func(x *domain.Item) { x.Step, x.StepStartedAt = "implement", e.clock.Now().Add(-time.Minute) })
	if err := e.svc.notesRated(e.p, a, next.ID); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), newID) {
		t.Fatalf("a delivery before rating: %v", err)
	}
	if n, err := e.svc.RateNotes(e.ctx, "demo", a, next.ID, []NoteVerdict{{NoteID: newID, Useful: true, Why: "kept the helpers in place"}}); err != nil || n != 1 {
		t.Fatalf("rate: %d %v", n, err)
	}
	if n, _ := e.svc.RateNotes(e.ctx, "demo", a, next.ID, []NoteVerdict{{NoteID: newID, Useful: false}}); n != 0 {
		t.Fatal("a note is rated once per prompt")
	}
	if _, err := e.svc.RateNotes(e.ctx, "demo", a, next.ID, []NoteVerdict{{NoteID: "M-4", Useful: true}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rating a note not given: %v", err)
	}
	if err := e.svc.notesRated(e.p, a, next.ID); err != nil {
		t.Fatalf("rated, the delivery goes: %v", err)
	}
	st := e.p.Snapshot().NoteStats[newID]
	if st == nil || st.Useful != 1 || st.Picked != 1 || st.Paths["file:a.go"] != 2 {
		t.Fatalf("stat %+v", st)
	}
	if got := e.p.Snapshot().RetrievalsOf(next.ID)[0].Hits[0].Rating; got != "useful" {
		t.Fatalf("the retrieval shows the verdict: %q", got)
	}
	v, err := e.svc.Knowledge(e.ctx, "demo", owner(), "")
	if err != nil || len(v.Notes) != 2 || len(v.Retrievals) != 1 {
		t.Fatalf("knowledge view %+v %v", v, err)
	}
	// In the middle of a step an agent asks the memory: the note comes
	// whole, is recorded as a recall, and must be rated before delivering.
	asker := e.create(NewItem{Title: "Asks a.go", Kind: "simple", Criteria: crit(ears), Priority: "P1"})
	e.mutate(asker.ID, func(x *domain.Item) { x.Step, x.StepStartedAt = "implement", e.clock.Now().Add(-time.Minute) })
	aa := agent("implementer", asker.ID, "implement")
	text, ids, err := e.svc.RecallNotes(e.ctx, "demo", aa, asker.ID, "where do the helpers of a.go go", []string{"a.go"})
	if err != nil || len(ids) != 1 || ids[0] != newID || !strings.Contains(text, "Helpers of a.go live after the exported functions") {
		t.Fatalf("recall %v %v\n%s", ids, err, text)
	}
	if err := e.svc.notesRated(e.p, aa, asker.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a recalled note is rated before delivering: %v", err)
	}
	if _, err := e.svc.RateNotes(e.ctx, "demo", aa, asker.ID, []NoteVerdict{{NoteID: newID, Useful: true}}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.notesRated(e.p, aa, asker.ID); err != nil {
		t.Fatalf("rated: %v", err)
	}
	// Not needed by a few steps, it stays: that weighs little.
	rate := func(title string, v NoteVerdict) {
		t.Helper()
		other := e.create(NewItem{Title: title, Kind: "simple", Criteria: crit(ears), Priority: "P1", Anchors: domain.Anchors{Files: []string{"a.go"}}})
		e.svc.notesPrompt(e.ctx, e.p, e.item(other.ID), "implementer-m1-1", "implement")
		v.NoteID = newID
		if _, err := e.svc.RateNotes(e.ctx, "demo", agent("implementer", other.ID, "implement"), other.ID, []NoteVerdict{v}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		rate("Not needed "+string(rune('a'+i)), NoteVerdict{Useful: false})
	}
	e.svc.holdHousekeeping(e.ctx, e.p)
	e.svc.sweepNotes(e.ctx, e.p, e.clock.Now())
	if st := e.p.Snapshot().NoteStats[newID]; st.Retired {
		t.Fatalf("three steps that did not need it retired it: %+v", st)
	}
	// Found wrong by agents of two items, it retires and stops being given.
	rate("Wrong a", NoteVerdict{Useful: false, Wrong: true})
	rate("Wrong b", NoteVerdict{Useful: false, Wrong: true})
	rate("Wrong c", NoteVerdict{Useful: false, Wrong: true}) // more found it wrong than useful
	e.clock.Advance(notesSweepEvery + time.Minute)
	e.svc.sweepNotes(e.ctx, e.p, e.clock.Now())
	if st := e.p.Snapshot().NoteStats[newID]; !st.Retired || st.RetiredWhy != "agents found it wrong or outdated" {
		t.Fatalf("stat after the sweep %+v", st)
	}
	if prompt := e.svc.notesPrompt(e.ctx, e.p, e.item(next.ID), "", ""); strings.Contains(prompt, newID) {
		t.Fatalf("a retired note is no longer given:\n%s", prompt)
	}
	// A later session of the same agent, which got no note, is not asked to
	// rate what an earlier session got.
	later := e.create(NewItem{Title: "Later a.go", Kind: "simple", Criteria: crit(ears), Priority: "P1", Anchors: domain.Anchors{Files: []string{"a.go"}}})
	la := agent("implementer", later.ID, "implement")
	e.mutate(later.ID, func(x *domain.Item) { x.Step, x.StepStartedAt = "implement", e.clock.Now().Add(-time.Minute) })
	e.svc.notesPrompt(e.ctx, e.p, e.item(later.ID), la.Name, "implement")
	if err := e.svc.notesRated(e.p, la, later.ID); err != nil {
		t.Fatalf("a session that got no note has nothing to rate: %v", err)
	}
	// Brought back, it is given again.
	if err := e.svc.RestoreNote(e.ctx, "demo", owner(), newID); err != nil {
		t.Fatal(err)
	}
	if prompt := e.svc.notesPrompt(e.ctx, e.p, e.item(later.ID), "", ""); !strings.Contains(prompt, newID) {
		t.Fatalf("a restored note is given again:\n%s", prompt)
	}
	// The owner retires it on their word (a workaround agents rate well):
	// it stops being given at once, with the reason recorded.
	if err := e.svc.RetireNote(e.ctx, "demo", owner(), newID, "a workaround Barnraise no longer needs"); err != nil {
		t.Fatal(err)
	}
	if st := e.p.Snapshot().NoteStats[newID]; !st.Retired || st.RetiredWhy != "a workaround Barnraise no longer needs" {
		t.Fatalf("stat after the owner retired it %+v", st)
	}
	if prompt := e.svc.notesPrompt(e.ctx, e.p, e.item(later.ID), "", ""); strings.Contains(prompt, newID) {
		t.Fatalf("a note the owner retired is still given:\n%s", prompt)
	}
	if err := e.svc.RetireNote(e.ctx, "demo", agent("implementer", later.ID, "implement"), newID, ""); err == nil {
		t.Fatal("an agent retired a note")
	}
	if err := e.svc.RestoreNote(e.ctx, "demo", owner(), newID); err != nil {
		t.Fatal(err)
	}
	// The next integration writes the restored note active again in the
	// file, for the clusters that do not share this state.
	wt := e.workspace(next.ID, nil)
	if err := e.svc.writeNotes(e.ctx, e.p, e.item(next.ID), wt); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(wt, domain.NotesFile))
	folded, _ := domain.ParseNotesFile(string(b))
	var status string
	for _, n := range folded {
		if n.ID == newID {
			status = n.Status
		}
	}
	if status != "active" {
		t.Fatalf("the file says %s is active again: %q\n%s", newID, status, b)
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

// The notes file folds by id: the latest line's text and status, the union
// of places and items, the most confirmations; a broken line is skipped.
func TestNotesFileFoldsVersionsByID(t *testing.T) {
	src := `{"id":"M-1","title":"Old","body":"first","files":["a.gd"],"learned_by":["I-1"],"confirmed_by_items":1,"status":"active","updated":"2026-11-01T00:00:00Z"}
not json
{"id":"M-2","title":"Other","body":"x","areas":["art"],"learned_by":["I-2"],"confirmed_by_items":1,"status":"active","updated":"2026-11-02T00:00:00Z"}
{"id":"M-1","title":"New","body":"second","files":["b.gd"],"learned_by":["I-3"],"confirmed_by_items":2,"status":"retired","updated":"2026-11-05T00:00:00Z"}
`
	notes, lines := domain.ParseNotesFile(src)
	if lines != 4 || len(notes) != 2 {
		t.Fatalf("%d lines, %d notes", lines, len(notes))
	}
	m1 := notes[0]
	if m1.Title != "New" || m1.Status != "retired" || m1.Confirmed != 2 || strings.Join(m1.Files, ",") != "a.gd,b.gd" || strings.Join(m1.Sources, ",") != "I-1,I-3" {
		t.Fatalf("folded %+v", m1)
	}
	again, _ := domain.ParseNotesFile(domain.RenderNotesFile(notes))
	if len(again) != 2 || again[0].Title != "New" || again[1].Areas[0] != "art" {
		t.Fatalf("rendered folded %+v", again)
	}
}
