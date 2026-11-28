package domain

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Ranking notes for an item: graph retrieval with a lexical signal, in the
// spirit of HippoRAG (personalized propagation over a knowledge graph
// seeded by the query), sized for a project's memory of tens of notes.
//
// The graph: the item's files are the seeds; they reach the files their
// code calls or is called by (the code graph, FileGraph) at half weight; a
// note hangs on the files, folders and globs it names and on its areas;
// notes learned by the same items are linked. A note is reached by the
// seeds through its files (directly or through a neighbour) and through
// the notes it is linked to. BM25 between the item's text and each note
// is the lexical signal; it decides whether a note reached only through
// its area or a linked note is about the item at all.
//
// Precision over recall: every note placed in a prompt costs tokens and
// attention, so a note enters only on a strong path, the scores are cut
// below a share of the best one, and at most Limit notes are returned.

// NoteQuery is what an item offers to rank notes against.
type NoteQuery struct {
	Files []string // the files the item touches, is anchored to or will change
	Areas []string
	Text  string // the item's title, description and criteria
	// Neighbors returns the files linked to one by calls; nil: no code graph.
	Neighbors func(file string) []string
	Now       time.Time
	Limit     int
	// Stats is how the notes were used so far: retired notes stay out,
	// useful ones weigh more, and a path step that led to unhelpful notes
	// weighs less.
	Stats map[string]*NoteStat
	// Step is the item's step the notes are for: a step that keeps not
	// needing a note no longer gets it (NoteStat.MutedFor).
	Step string
}

const (
	neighborWeight   = 0.5  // a file reached through the code graph
	neighborsPerFile = 8    // files followed from one seed
	neighborsTotal   = 40   // files followed in all
	linkedWeight     = 0.3  // a note linked to a reached note
	areaWeight       = 0.4  // a note on one of the item's areas
	lexicalFloor     = 0.25 // normalized BM25 that makes a weak path count
	relativeCut      = 0.35 // below this share of the best score, out
)

// noteTerms are a text's searchable words, repeated as often as they occur.
func noteTerms(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
	}) {
		if len(w) >= 3 && !stopWords[w] && strings.Trim(w, "0123456789") != "" {
			out = append(out, w)
		}
	}
	return out
}

// bm25 scores each document against the query terms (k1 1.2, b 0.75),
// normalized so the best document scores 1.
func bm25(docs [][]string, query []string) []float64 {
	n := float64(len(docs))
	scores := make([]float64, len(docs))
	if n == 0 || len(query) == 0 {
		return scores
	}
	df := map[string]int{}
	total := 0
	tfs := make([]map[string]int, len(docs))
	for i, d := range docs {
		tfs[i] = map[string]int{}
		seen := map[string]bool{}
		for _, t := range d {
			tfs[i][t]++
			if !seen[t] {
				df[t]++
				seen[t] = true
			}
		}
		total += len(d)
	}
	avg := float64(total) / n
	if avg == 0 {
		return scores
	}
	q := map[string]bool{}
	for _, t := range query {
		q[t] = true
	}
	best := 0.0
	for i, d := range docs {
		for t := range q {
			tf := float64(tfs[i][t])
			if tf == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(df[t])+0.5)/(float64(df[t])+0.5))
			scores[i] += idf * tf * 2.2 / (tf + 1.2*(0.25+0.75*float64(len(d))/avg))
		}
		best = max(best, scores[i])
	}
	if best > 0 {
		for i := range scores {
			scores[i] /= best
		}
	}
	return scores
}

// RankNotes picks the few active notes that concern an item, the most
// relevant first.
func RankNotes(notes []*Note, q NoteQuery) []*Note {
	picked, _, _ := RankNotesTrace(notes, q)
	return picked
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

// RankNotesTrace ranks the notes and says how: every note that qualified,
// with the path that reached it, its scores and whether it was picked,
// and the files the code graph reached from each seed.
func RankNotesTrace(notes []*Note, q NoteQuery) ([]*Note, []NoteHit, map[string][]string) {
	if q.Limit <= 0 {
		return nil, nil, nil
	}
	var active []*Note
	for _, n := range notes {
		st := q.Stats[n.ID]
		restored := st != nil && st.Restored && !st.Retired && strings.EqualFold(n.Status, "retired")
		if (n.Active(q.Now) || restored) && (st == nil || !st.Retired) && !st.MutedFor(q.Step) {
			active = append(active, n)
		}
	}
	if len(active) == 0 {
		return nil, nil, nil
	}
	// Seeds and the files the code graph reaches from them.
	reach := map[string]float64{}
	from := map[string]string{} // neighbour -> the seed it was reached from
	for _, f := range q.Files {
		if f = strings.TrimPrefix(f, "./"); f != "" {
			reach[f] = 1
		}
	}
	reached := map[string][]string{}
	if q.Neighbors != nil {
		followed := 0
		for _, f := range Dedupe(q.Files) {
			if followed >= neighborsTotal {
				break
			}
			nb := q.Neighbors(f)
			if len(nb) > neighborsPerFile {
				nb = nb[:neighborsPerFile]
			}
			for _, x := range nb {
				if _, seen := reach[x]; !seen {
					reach[x] = neighborWeight
					from[x] = f
					reached[f] = append(reached[f], x)
					followed++
				}
			}
		}
	}
	var areaNames []string
	for _, a := range q.Areas {
		if a = AreaName(a); a != "" && a != "general" {
			areaNames = append(areaNames, a)
		}
	}
	docs := make([][]string, len(active))
	for i, n := range active {
		docs[i] = append(append(noteTerms(n.Title), noteTerms(n.Title)...), noteTerms(n.Body)...)
	}
	lex := bm25(docs, noteTerms(q.Text))
	pathOf := func(file string) []string {
		if seed, ok := from[file]; ok {
			return []string{"file:" + seed, "neighbor:" + file}
		}
		return []string{"file:" + file}
	}
	graph := make([]float64, len(active))
	paths := make([][]string, len(active))
	area := make([]string, len(active))
	for i, n := range active {
		best, hits, bestFile := 0.0, 0, ""
		for _, p := range n.Files {
			w, wf := 0.0, ""
			for f, fw := range reach {
				if fileMatches(p, f) && (fw > w || fw == w && f < wf) {
					w, wf = fw, f
				}
			}
			if w > 0 {
				hits++
				if w > best || w == best && wf < bestFile {
					best, bestFile = w, wf
				}
			}
		}
		if hits > 1 {
			best += 0.25 * float64(min(hits-1, 2))
		}
		if bestFile != "" {
			paths[i] = append(pathOf(bestFile), "note:"+n.ID)
		}
		graph[i] = best
		for _, a := range n.Areas {
			if contains(areaNames, a) {
				area[i] = a
			}
		}
	}
	linked := make([]float64, len(active))
	linkPath := make([][]string, len(active))
	for i, n := range active {
		for j, m := range active {
			if i != j && graph[j] > 0 && overlap(n.Sources, m.Sources) && linkedWeight*graph[j] > linked[i] {
				linked[i] = linkedWeight * graph[j]
				linkPath[i] = append(append([]string(nil), paths[j]...), "note:"+n.ID)
			}
		}
	}
	var hits []NoteHit
	best := 0.0
	for i, n := range active {
		strong := graph[i] >= neighborWeight
		weak := (area[i] != "" || linked[i] > 0) && lex[i] >= lexicalFloor
		if !strong && !weak {
			continue
		}
		path := paths[i]
		switch {
		case !strong && linked[i] > 0:
			path = linkPath[i]
		case !strong:
			path = []string{"area:" + area[i], "note:" + n.ID}
		}
		st := q.Stats[n.ID]
		g := 2 * graph[i]
		if st != nil && len(path) >= 2 {
			// A path step that led to unhelpful notes weighs less, a useful one more.
			g *= 1 + 0.15*float64(clampInt(st.Paths[path[len(path)-2]], -3, 3))
		}
		score := g + 1.5*lex[i] + linked[i] + 0.1*float64(min(n.Confirmed, 6)) + 0.35*float64(clampInt(st.Net(), -3, 5))
		if area[i] != "" {
			score += areaWeight
		}
		hits = append(hits, NoteHit{ID: n.ID, Title: n.Title, Score: round3(score), Graph: round3(graph[i]), Lexical: round3(lex[i]),
			Linked: round3(linked[i]), Area: area[i] != "", Path: path})
		best = max(best, score)
	}
	byID := map[string]*Note{}
	for _, n := range active {
		byID[n.ID] = n
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		ua, ub := byID[a.ID].Updated, byID[b.ID].Updated
		if !ua.Equal(ub) {
			return ua.After(ub)
		}
		return a.ID < b.ID
	})
	var picked []*Note
	for i := range hits {
		if hits[i].Score < round3(relativeCut*best) || len(picked) == q.Limit {
			continue
		}
		hits[i].Picked = true
		picked = append(picked, byID[hits[i].ID])
	}
	if len(hits) > 3*q.Limit {
		hits = hits[:3*q.Limit]
	}
	return picked, hits, reached
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }
