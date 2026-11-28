package domain

import (
	"sort"
	"strings"
	"testing"
	"time"
)

func TestNormalizeNoteKeepsNotesAboutTheProject(t *testing.T) {
	ok := NoteProposal{Title: "  Pixel fonts need two imports.  ", Body: "The first headless import loads the .fnt before importing it; run the import twice.",
		Files: []string{"art/pixel/ui/font/", "../etc/passwd", ""}, Areas: []string{"A-art", "general"}}
	np, err := NormalizeNote(ok)
	if err != nil {
		t.Fatal(err)
	}
	if np.Title != "Pixel fonts need two imports" || strings.Join(np.Files, ",") != "art/pixel/ui/font" || strings.Join(np.Areas, ",") != "art" {
		t.Fatalf("normalized %+v", np)
	}
	for name, bad := range map[string]NoteProposal{
		"short title": {Title: "fonts", Body: ok.Body, Files: ok.Files},
		"short body":  {Title: ok.Title, Body: "run it twice", Files: ok.Files},
		"about I-42":  {Title: ok.Title, Body: "I-42 found that the import must run twice before the fonts load.", Files: ok.Files},
		"no place":    {Title: ok.Title, Body: ok.Body},
		"long body":   {Title: ok.Title, Body: strings.Repeat("a", NoteBodyMax+1), Files: ok.Files},
		"many files":  {Title: ok.Title, Body: ok.Body, Files: strings.Split("a,b,c,d,e,f,g,h,i", ",")},
	} {
		if _, err := NormalizeNote(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSameNoteAndRelevantNotes(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	fonts := &Note{ID: "M-1", Title: "Pixel fonts need two imports on a fresh checkout", Body: "The first headless import loads the fnt before importing it.",
		Files: []string{"art/pixel/ui/font"}, Confirmed: 1, Updated: now, ReviewBy: now.Add(time.Hour)}
	if !fonts.SameNote(NoteProposal{Title: "Pixel fonts need two imports on a new checkout", Body: "anything", Files: []string{"x"}}) {
		t.Fatal("close titles are the same note")
	}
	if fonts.SameNote(NoteProposal{Title: "Tests point XDG_DATA_HOME at a throwaway folder", Body: "So they never touch a player's saves.", Files: []string{"tests"}}) {
		t.Fatal("different notes")
	}
	glob := &Note{ID: "M-2", Title: "Godot shaders compile on first use", Body: "Warm the livery shader before the first frame.", Files: []string{"**/*.gdshader"}, Confirmed: 4, Updated: now}
	lodge := &Note{ID: "M-3", Title: "Lodge book pages redraw on locale change", Body: "Call the page builder again after switching the language.", Areas: []string{"lodge"}, Confirmed: 1, Updated: now}
	vague := &Note{ID: "M-7", Title: "Save files live under user", Body: "Profiles and upgrades are stored in user data.", Areas: []string{"lodge"}, Confirmed: 1, Updated: now}
	retired := &Note{ID: "M-4", Title: "Old", Body: "b", Files: []string{"art/pixel/ui/font"}, Status: "retired"}
	expired := &Note{ID: "M-5", Title: "Expired", Body: "b", Files: []string{"art/pixel/ui/font"}, Confirmed: 1, ReviewBy: now.Add(-time.Hour)}
	kept := &Note{ID: "M-6", Title: "Kept", Body: "b", Files: []string{"art/pixel/ui/font"}, Confirmed: 3, ReviewBy: now.Add(-time.Hour)}
	all := []*Note{fonts, glob, lodge, vague, retired, expired, kept}
	item := "Lodge book: the page builder keeps its layout when the language changes"
	got := RelevantNotes(all, []string{"art/pixel/ui/font/bastion.fnt", "mason_livery.gdshader"}, []string{"A-lodge", "general"}, item, now, 10)
	var ids []string
	for _, n := range got {
		ids = append(ids, n.ID)
	}
	// Notes on the item's files first, then the lodge note that shares its
	// subject; the vague lodge note shares only the area and stays out.
	if strings.Join(ids, ",") != "M-2,M-6,M-1,M-3" {
		t.Fatalf("picked %v", ids)
	}
	if len(RelevantNotes(all, []string{"other.gd"}, []string{"general"}, item, now, 10)) != 0 {
		t.Fatal("nothing concerns other.gd, and general is no area")
	}
	if len(RelevantNotes(all, []string{"art/pixel/ui/font/x"}, nil, "", now, 1)) != 1 {
		t.Fatal("limit")
	}
}

func TestLessonWorthy(t *testing.T) {
	for _, c := range []struct {
		step, reason string
		want         bool
	}{
		{"review", "C5 is not met: no before/after screenshots are committed", true},
		{"check", "check main failed: FAIL the Field Plan has a Hut tab", true},
		{"integrate", "merge queue: rebase on main conflicts: bastion.gd", false},
		{"check", "mktemp: falhou em criar o arquivo: Permissão negada", false},
		{"check", "ERROR: Could not create directory: '/home/x/.local/share/godot'", false},
		{"implement", "the session ended: claude-1 is out of limits", false},
	} {
		if got := LessonWorthy(c.step, c.reason); got != c.want {
			t.Errorf("%s %q: %v", c.step, c.reason, got)
		}
	}
	lessons := []*Lesson{{ID: "L-1", Step: "integrate", Reason: "rebase conflict", Files: []string{"a.go"}},
		{ID: "L-2", Step: "review", Reason: "the test asserts nothing", Files: []string{"a.go"}, Count: 1, UpdatedAt: time.Unix(0, 0)},
		{ID: "L-3", Step: "review", Reason: "the test asserts nothing", Files: []string{"a.go"}, Count: 1, UpdatedAt: time.Unix(0, 0).Add(29 * 24 * time.Hour)}}
	got := RelevantLessons(lessons, []string{"a.go"}, nil, 5, time.Unix(0, 0).Add(40*24*time.Hour))
	if len(got) != 1 || got[0].ID != "L-3" {
		t.Fatalf("unworthy and stale lessons stay out: %v", got)
	}
}

// The code graph reaches notes on the files the item's files call or are
// called by; a note learned with a reached one comes along only if it is
// about the item's subject; a weak path is cut.
func TestRankNotesFollowsTheCodeGraph(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	neighbor := &Note{ID: "M-1", Title: "PixelUI.whole only grows sprites", Body: "Callers must shrink by whole divisors themselves.", Files: []string{"pixel_ui.gd"}, Sources: []string{"I-9"}, Confirmed: 1, Updated: now}
	sibling := &Note{ID: "M-2", Title: "Icon cells scale by the tallest drawing", Body: "Row icons share one cell, bottom-aligned.", Files: []string{"tactical_entry.gd"}, Sources: []string{"I-9"}, Confirmed: 1, Updated: now}
	offTopic := &Note{ID: "M-3", Title: "Sound bank lanes", Body: "Each cue reserves a voice lane.", Files: []string{"sound_bank.gd"}, Sources: []string{"I-9"}, Confirmed: 1, Updated: now}
	far := &Note{ID: "M-4", Title: "Meadow tiles", Body: "Terrain is placed by meadow.gd.", Files: []string{"meadow.gd"}, Confirmed: 1, Updated: now}
	graph := map[string][]string{"lodge_catalog.gd": {"pixel_ui.gd"}}
	q := NoteQuery{Files: []string{"lodge_catalog.gd"}, Text: "Fit the constructions list: icons inside their rows, one icon cell scale",
		Neighbors: func(f string) []string { return graph[f] }, Now: now, Limit: 4}
	var ids []string
	for _, n := range RankNotes([]*Note{neighbor, sibling, offTopic, far}, q) {
		ids = append(ids, n.ID)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "M-1,M-2" {
		t.Fatalf("ranked %v: the neighbour's note and the linked note on the item's subject, nothing else", ids)
	}
	q.Neighbors = nil
	if got := RankNotes([]*Note{neighbor, sibling, offTopic, far}, q); len(got) != 0 {
		t.Fatalf("without the code graph nothing reaches these notes: %v", got)
	}
}

// A step that kept not needing a note no longer gets it; the other steps
// still do.
func TestANoteStopsGoingToAStepThatNeverNeedsIt(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	n := &Note{ID: "M-1", Title: "Pixel fonts need two imports", Body: "Import twice.", Files: []string{"a.gd"}, Confirmed: 1, Updated: now}
	s := &State{}
	for i := range 3 {
		s.applyKnowledge(EvKnowledgeRated, &KnowledgeEvent{Rating: &NoteRating{NoteID: "M-1", ItemID: "I-" + string(rune('1'+i)), Step: "review", Why: "the review did not touch fonts", At: now}})
	}
	s.applyKnowledge(EvKnowledgeRated, &KnowledgeEvent{Rating: &NoteRating{NoteID: "M-1", ItemID: "I-9", Step: "implement", Useful: true, At: now}})
	st := s.NoteStats["M-1"]
	if !st.MutedFor("review") || st.MutedFor("implement") || len(st.Reasons) != 3 {
		t.Fatalf("stat %+v", st)
	}
	q := NoteQuery{Files: []string{"a.gd"}, Now: now, Limit: 4, Stats: s.NoteStats}
	q.Step = "review"
	if got := RankNotes([]*Note{n}, q); len(got) != 0 {
		t.Fatal("the review no longer gets it")
	}
	q.Step = "implement"
	if got := RankNotes([]*Note{n}, q); len(got) != 1 {
		t.Fatal("the implementer still does")
	}
	if RetireReason(n, st, now) != "" {
		t.Fatal("three steps that did not need it do not retire it")
	}
}
