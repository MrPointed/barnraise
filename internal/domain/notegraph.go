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
	if q.Limit <= 0 {
		return nil
	}
	var active []*Note
	for _, n := range notes {
		if n.Active(q.Now) {
			active = append(active, n)
		}
	}
	if len(active) == 0 {
		return nil
	}
	// Seeds and the files the code graph reaches from them.
	reach := map[string]float64{}
	for _, f := range q.Files {
		if f = strings.TrimPrefix(f, "./"); f != "" {
			reach[f] = 1
		}
	}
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
				if _, seed := reach[x]; !seed {
					reach[x] = max(reach[x], neighborWeight)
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
	// The lexical signal, over the notes themselves (titles count twice).
	docs := make([][]string, len(active))
	for i, n := range active {
		docs[i] = append(append(noteTerms(n.Title), noteTerms(n.Title)...), noteTerms(n.Body)...)
	}
	lex := bm25(docs, noteTerms(q.Text))
	// Propagation from the seeds to the notes through their files.
	graph := make([]float64, len(active))
	area := make([]bool, len(active))
	for i, n := range active {
		best, hits := 0.0, 0
		for _, p := range n.Files {
			w := 0.0
			for f, fw := range reach {
				if fileMatches(p, f) {
					w = max(w, fw)
				}
			}
			if w > 0 {
				hits++
				best = max(best, w)
			}
		}
		if hits > 1 {
			best += 0.25 * float64(min(hits-1, 2))
		}
		graph[i] = best
		for _, a := range n.Areas {
			if contains(areaNames, a) {
				area[i] = true
			}
		}
	}
	// One step along the links between notes learned by the same items.
	linked := make([]float64, len(active))
	for i, n := range active {
		for j, m := range active {
			if i != j && graph[j] > 0 && overlap(n.Sources, m.Sources) {
				linked[i] = max(linked[i], linkedWeight*graph[j])
			}
		}
	}
	type scored struct {
		n     *Note
		score float64
	}
	var out []scored
	best := 0.0
	for i, n := range active {
		strong := graph[i] >= neighborWeight
		weak := (area[i] || linked[i] > 0) && lex[i] >= lexicalFloor
		if !strong && !weak {
			continue
		}
		score := 2*graph[i] + 1.5*lex[i] + linked[i] + 0.1*float64(min(n.Confirmed, 6))
		if area[i] {
			score += areaWeight
		}
		out = append(out, scored{n, score})
		best = max(best, score)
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
	var res []*Note
	for _, s := range out {
		if s.score < relativeCut*best || len(res) == q.Limit {
			break
		}
		res = append(res, s.n)
	}
	return res
}
