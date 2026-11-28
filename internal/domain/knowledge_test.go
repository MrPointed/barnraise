package domain

import (
	"strings"
	"testing"
	"time"
)

func TestNotesFileRoundTripAndIDs(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	n := &Note{ID: NewNoteID("Fonts need two imports", "I-4"), Title: "Fonts need two imports", Body: "Import twice.",
		Files: []string{"art/font"}, Areas: []string{"art"}, Sources: []string{"I-4"}, Confirmed: 2, Updated: now, ReviewBy: now.Add(24 * time.Hour)}
	if !strings.HasPrefix(n.ID, "M-") || len(n.ID) != 8 || NewNoteID("Fonts need two imports", "I-5") == n.ID {
		t.Fatalf("id %s", n.ID)
	}
	if NormalizeNoteID(" m-ABC123 ") != "M-abc123" || NormalizeNoteID("x") != "x" {
		t.Fatal("normalize")
	}
	line := NoteLine(n)
	if !strings.HasSuffix(line, "\n") || !strings.Contains(line, `"learned_by":["I-4"]`) || !strings.Contains(line, `"confirmed_by_items":2`) {
		t.Fatalf("line %s", line)
	}
	other := &Note{ID: "M-1", Title: "Other", Body: "b"}
	got, lines := ParseNotesFile(RenderNotesFile([]*Note{n, other}))
	if lines != 2 || len(got) != 2 || got[0].ID != "M-1" || got[1].Title != n.Title || got[1].Confirmed != 2 || got[0].Status != "active" {
		t.Fatalf("parsed %+v", got)
	}
	if def("", "x") != "x" || def("y", "x") != "y" {
		t.Fatal("def")
	}
}

func TestMarkdownNotesParseAndRender(t *testing.T) {
	src := "---\nid: M-7\ntitle: \"Fonts: two imports\"\nstatus: retired\nfiles:\n  - art/font\n  - \"*.fnt\"\nareas: [art]\nsources: [I-1, I-2]\nconfirmed: 3\nupdated_at: 2026-11-01\nreview_by: 2027-01-01\n---\n\n# Fonts: two imports\n\nBody text.\n"
	n := ParseNote(".barnraise/memories/M-7-fonts.md", src)
	if n.ID != "M-7" || n.Title != "Fonts: two imports" || n.Status != "retired" || strings.Join(n.Files, ",") != "art/font,*.fnt" ||
		strings.Join(n.Sources, ",") != "I-1,I-2" || n.Confirmed != 3 || n.Body != "Body text." || n.Updated.IsZero() || n.ReviewBy.IsZero() {
		t.Fatalf("parsed %+v", n)
	}
	back := ParseNote(n.Path, RenderNote(n))
	if back.Title != n.Title || back.Status != "retired" || strings.Join(back.Files, ",") != "art/font,*.fnt" || back.Confirmed != 3 {
		t.Fatalf("round trip %+v", back)
	}
	plain := ParseNote(".barnraise/memories/M-12-x.md", "Plain title\nand a body")
	if plain.ID != "M-12" || plain.Title != "Plain title" || plain.Body != "and a body" || plain.Confirmed != 1 {
		t.Fatalf("plain %+v", plain)
	}
	if NoteID("notes.md") != "" || NoteSlug("Fonts: Two Imports!") == "" {
		t.Fatal("ids and slugs")
	}
	if frontValue(" 'quoted' ") != "quoted" || len(frontList("[a, \"b\", ]")) != 2 || quoteFront("plain") != "plain" || quoteFront("a: b") == "a: b" {
		t.Fatal("front matter helpers")
	}
	if listFront([]string{"a", "b c:"}) != `[a, "b c:"]` {
		t.Fatalf("list %s", listFront([]string{"a", "b c:"}))
	}
}

func TestSameNoteByPlaces(t *testing.T) {
	n := &Note{Title: "Shader warm up before the first frame", Body: "Warm the livery shader before the first frame renders.", Files: []string{"art/shaders"}}
	same := NoteProposal{Title: "Warm shaders early", Body: "Warm the livery shader before the first frame renders, or it stutters.", Files: []string{"art/shaders/livery.gdshader"}}
	if !n.SameNote(same) {
		t.Fatal("close text on the same folder is the same note")
	}
	elsewhere := same
	elsewhere.Files = []string{"ui/menu.gd"}
	if n.SameNote(elsewhere) {
		t.Fatal("close text about other files is another note")
	}
	if !placesMeet([]string{"**/*.gdshader"}, []string{"a/b.gdshader"}) || placesMeet([]string{"a"}, []string{"b"}) {
		t.Fatal("places")
	}
}

func TestKnowledgeEventsFoldIntoTheState(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	s := &State{}
	r := &Retrieval{ID: "I-1#a@1", ItemID: "I-1", Agent: "a", Step: "implement", At: now,
		Hits: []NoteHit{{ID: "M-1", Picked: true, Path: []string{"file:x.gd", "note:M-1"}}, {ID: "M-2", Picked: false, Path: []string{"note:M-2"}}}}
	s.applyKnowledge(EvKnowledgeRetrieved, &KnowledgeEvent{Retrieval: r})
	s.applyKnowledge(EvKnowledgeRetrieved, &KnowledgeEvent{})
	if st := s.NoteStats["M-1"]; st.Picked != 1 || st.Considered != 1 || s.NoteStats["M-2"].Picked != 0 {
		t.Fatalf("stats %+v", s.NoteStats)
	}
	if h := r.Hits[0]; h.Via() != "file:x.gd" || (NoteHit{Path: []string{"note:M-1"}}).Via() != "" {
		t.Fatal("via")
	}
	got, hit, ok := s.LastGiven("I-1", "a", "M-1")
	if !ok || got.ID != r.ID || hit.ID != "M-1" {
		t.Fatal("last given")
	}
	if _, _, ok := s.LastGiven("I-1", "a", "M-2"); ok {
		t.Fatal("a note not picked was not given")
	}
	for _, v := range []NoteRating{
		{NoteID: "M-1", ItemID: "I-1", Agent: "a", Useful: true, Via: "file:x.gd", Step: "implement", At: now},
		{NoteID: "M-1", ItemID: "I-2", Wrong: true, Why: "outdated", Step: "review", At: now},
		{NoteID: "M-1", ItemID: "I-3", Why: "not for this step", Step: "review", At: now},
	} {
		v := v
		s.applyKnowledge(EvKnowledgeRated, &KnowledgeEvent{Rating: &v})
	}
	s.applyKnowledge(EvKnowledgeRated, &KnowledgeEvent{})
	st := s.NoteStats["M-1"]
	if st.Useful != 1 || st.Wrong != 1 || st.Unhelpful != 1 || st.Paths["file:x.gd"] != 2 || len(st.Reasons) != 2 || st.Steps["review"].Wrong != 1 ||
		s.RetrievalsOf("I-1")[0].Hits[0].Rating != "useful" {
		t.Fatalf("after ratings %+v", st)
	}
	c := st.Clone()
	c.Paths["file:x.gd"] = 9
	c.Steps["review"].Wrong = 9
	if st.Paths["file:x.gd"] != 2 || st.Steps["review"].Wrong != 1 {
		t.Fatal("clone shares maps")
	}
	if list := s.NoteStatList(); len(list) != 2 || list[0].ID != "M-2" && list[0].Net() < list[1].Net() {
		t.Fatalf("list %+v", list)
	}
	s.applyKnowledge(EvKnowledgeRetired, &KnowledgeEvent{NoteID: "M-1", Why: "test"})
	if !s.NoteStats["M-1"].Retired {
		t.Fatal("retired")
	}
	s.applyKnowledge(EvKnowledgeRestored, &KnowledgeEvent{NoteID: "M-1"})
	if st := s.NoteStats["M-1"]; st.Retired || !st.Restored || st.Useful != 0 {
		t.Fatalf("restored %+v", st)
	}
	if len(s.RetrievalsOf("")) != 1 || len(s.RetrievalsOf("I-9")) != 0 {
		t.Fatal("retrievals of")
	}
	var nilStat *NoteStat
	if nilStat.Net() != 0 || nilStat.MutedFor("x") {
		t.Fatal("nil stat")
	}
}

func TestRetireReasons(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	n := &Note{ID: "M-1", Updated: now, Confirmed: 1}
	if RetireReason(n, nil, now) != "" {
		t.Fatal("no use, recent: stays")
	}
	if RetireReason(n, &NoteStat{Wrong: 2, WrongItems: []string{"I-1", "I-2"}}, now) != "agents found it wrong or outdated" {
		t.Fatal("wrong twice")
	}
	if RetireReason(n, &NoteStat{Wrong: 2, WrongItems: []string{"I-1"}}, now) != "" {
		t.Fatal("wrong by one item only: stays")
	}
	if RetireReason(n, &NoteStat{Unhelpful: 10}, now) == "" || RetireReason(n, &NoteStat{Unhelpful: 10, Useful: 1}, now) != "" {
		t.Fatal("ten not needed")
	}
	if RetireReason(n, nil, now.Add(50*24*time.Hour)) == "" {
		t.Fatal("long unused")
	}
	if RetireReason(n, &NoteStat{Retired: true, Unhelpful: 20}, now) != "" {
		t.Fatal("already retired")
	}
}
