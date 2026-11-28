package domain

import (
	"sort"
	"strings"
	"time"
)

// How the project's memory is used. Every time an agent's prompt is built
// the notes ranked for its item are recorded (a Retrieval: the item's files,
// the files the code graph reached from them, every note considered with
// the path that reached it and its scores, and which were given). Agents
// then rate the notes they were given: useful, or not. The ratings move a
// note's standing (NoteStat), and the paths too: a note that was not useful
// when reached through one file weighs less through that file next time.
// Notes that agents keep finding unhelpful, or that nobody is given for a
// long time, retire by themselves. Events carry all of it, so every machine
// of the cluster has the same standing.

const (
	EvKnowledgeRetrieved = "knowledge.retrieved"
	EvKnowledgeRated     = "knowledge.rated"
	EvKnowledgeRetired   = "knowledge.retired"
	// EvKnowledgeRestored brings a retired note back with a clean standing.
	EvKnowledgeRestored = "knowledge.restored"
)

// retrievalWindow bounds the retrievals kept in the state.
const retrievalWindow = 200

// NoteHit is one note a retrieval considered.
type NoteHit struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Score   float64 `json:"score"`
	Graph   float64 `json:"graph"`   // reached through the code graph (1 seed, 0.5 neighbour)
	Lexical float64 `json:"lexical"` // BM25 against the item, best = 1
	Linked  float64 `json:"linked"`  // reached through a note learned with it
	Area    bool    `json:"area,omitempty"`
	// Path is how it was reached, from the item: "file:a.gd", "neighbor:b.gd",
	// "note:M-3", "area:lodge", ending at the note.
	Path   []string `json:"path"`
	Picked bool     `json:"picked"`
	// Rating is the agent's verdict once given: useful, unhelpful, or "".
	Rating string `json:"rating,omitempty"`
}

// Via is the last step before the note on its path ("" when direct).
func (h NoteHit) Via() string {
	if len(h.Path) < 2 {
		return ""
	}
	return h.Path[len(h.Path)-2]
}

// Retrieval is one ranking of the notes for an agent's step.
type Retrieval struct {
	ID     string    `json:"id"` // item#agent@unix
	ItemID string    `json:"item_id"`
	Agent  string    `json:"agent"`
	Step   string    `json:"step"`
	At     time.Time `json:"at"`
	Seeds  []string  `json:"seeds"`
	// Neighbors are the files the code graph reached, by seed.
	Neighbors map[string][]string `json:"neighbors,omitempty"`
	Hits      []NoteHit           `json:"hits"`
}

// NoteRating is an agent's verdict on a note it was given.
type NoteRating struct {
	NoteID string    `json:"note_id"`
	ItemID string    `json:"item_id"`
	Agent  string    `json:"agent"`
	Useful bool      `json:"useful"`
	Why    string    `json:"why,omitempty"`
	Via    string    `json:"via,omitempty"` // the path step that reached it
	At     time.Time `json:"at"`
}

// NoteStat is a note's standing from its use.
type NoteStat struct {
	ID         string    `json:"id"`
	Considered int       `json:"considered"`
	Picked     int       `json:"picked"`
	Useful     int       `json:"useful"`
	Unhelpful  int       `json:"unhelpful"`
	LastPicked time.Time `json:"last_picked,omitzero"`
	LastUseful time.Time `json:"last_useful,omitzero"`
	Retired    bool      `json:"retired,omitempty"`
	RetiredWhy string    `json:"retired_why,omitempty"`
	// Restored: brought back after a retirement; the notes file may still
	// say retired until the next integration writes it again.
	Restored bool `json:"restored,omitempty"`
	// Paths is the net usefulness of the note through each path step
	// ("neighbor:b.gd" -> -2).
	Paths map[string]int `json:"paths,omitempty"`
}

// Net is useful minus unhelpful ratings.
func (s *NoteStat) Net() int {
	if s == nil {
		return 0
	}
	return s.Useful - s.Unhelpful
}

// Clone copies a stat.
func (s *NoteStat) Clone() *NoteStat {
	c := *s
	if s.Paths != nil {
		c.Paths = make(map[string]int, len(s.Paths))
		for k, v := range s.Paths {
			c.Paths[k] = v
		}
	}
	return &c
}

// KnowledgeEvent is the payload of the knowledge events.
type KnowledgeEvent struct {
	Retrieval *Retrieval  `json:"retrieval,omitempty"`
	Rating    *NoteRating `json:"rating,omitempty"`
	NoteID    string      `json:"note_id,omitempty"` // retired
	Why       string      `json:"why,omitempty"`
}

func (s *State) noteStat(id string) *NoteStat {
	if s.NoteStats == nil {
		s.NoteStats = map[string]*NoteStat{}
	}
	st := s.NoteStats[id]
	if st == nil {
		st = &NoteStat{ID: id}
		s.NoteStats[id] = st
	}
	return st
}

// applyKnowledge folds a knowledge event into the state.
func (s *State) applyKnowledge(typ string, k *KnowledgeEvent) {
	switch typ {
	case EvKnowledgeRetrieved:
		r := k.Retrieval
		if r == nil {
			return
		}
		for _, h := range r.Hits {
			st := s.noteStat(h.ID)
			st.Considered++
			if h.Picked {
				st.Picked++
				if r.At.After(st.LastPicked) {
					st.LastPicked = r.At
				}
			}
		}
		s.Retrievals = append(s.Retrievals, r)
		if len(s.Retrievals) > retrievalWindow {
			s.Retrievals = s.Retrievals[len(s.Retrievals)-retrievalWindow:]
		}
	case EvKnowledgeRated:
		r := k.Rating
		if r == nil {
			return
		}
		st := s.noteStat(r.NoteID)
		delta := -1
		if r.Useful {
			st.Useful++
			delta = 1
			if r.At.After(st.LastUseful) {
				st.LastUseful = r.At
			}
		} else {
			st.Unhelpful++
		}
		if r.Via != "" {
			if st.Paths == nil {
				st.Paths = map[string]int{}
			}
			st.Paths[r.Via] += delta
		}
		// Mark the verdict on the latest retrieval that gave the note.
		for i := len(s.Retrievals) - 1; i >= 0; i-- {
			ret := s.Retrievals[i]
			if ret.ItemID != r.ItemID || (r.Agent != "" && ret.Agent != r.Agent) {
				continue
			}
			for j := range ret.Hits {
				if ret.Hits[j].ID == r.NoteID && ret.Hits[j].Picked {
					ret.Hits[j].Rating = map[bool]string{true: "useful", false: "unhelpful"}[r.Useful]
					return
				}
			}
		}
	case EvKnowledgeRetired:
		st := s.noteStat(k.NoteID)
		st.Retired, st.RetiredWhy, st.Restored = true, k.Why, false
	case EvKnowledgeRestored:
		if s.NoteStats == nil {
			s.NoteStats = map[string]*NoteStat{}
		}
		s.NoteStats[k.NoteID] = &NoteStat{ID: k.NoteID, Restored: true}
	}
}

// LastGiven is the latest retrieval that gave a note to an item's agent.
func (s *State) LastGiven(itemID, agent, noteID string) (Retrieval, NoteHit, bool) {
	for i := len(s.Retrievals) - 1; i >= 0; i-- {
		r := s.Retrievals[i]
		if r.ItemID != itemID || (agent != "" && r.Agent != agent) {
			continue
		}
		for _, h := range r.Hits {
			if h.ID == noteID && h.Picked {
				return *r, h, true
			}
		}
	}
	return Retrieval{}, NoteHit{}, false
}

// Retirement rules: a note agents keep rating unhelpful, or one nobody was
// given for long. How often a note was given proves nothing: a prompt is
// built again for every session, and a session that never gets to rate
// says nothing about the note.
const (
	retireUnhelpfulMin = 3
	retireUnusedAfter  = 45 * 24 * time.Hour
)

// RetireReason says why a note should retire now, "" when it should stay.
func RetireReason(n *Note, st *NoteStat, now time.Time) string {
	if st != nil && st.Retired {
		return ""
	}
	if st != nil && st.Unhelpful >= retireUnhelpfulMin && st.Unhelpful > 2*st.Useful {
		return "agents found it unhelpful"
	}
	last := n.Updated
	if st != nil && st.LastPicked.After(last) {
		last = st.LastPicked
	}
	if st != nil && st.LastUseful.After(last) {
		last = st.LastUseful
	}
	if !last.IsZero() && now.Sub(last) > retireUnusedAfter && st.Net() <= 0 && n.Confirmed < 3 {
		return "nobody needed it for a long time"
	}
	return ""
}

// RetrievalsOf lists the retrievals of an item, the latest first.
func (s *State) RetrievalsOf(itemID string) []*Retrieval {
	var out []*Retrieval
	for i := len(s.Retrievals) - 1; i >= 0; i-- {
		if itemID == "" || s.Retrievals[i].ItemID == itemID {
			out = append(out, s.Retrievals[i])
		}
	}
	return out
}

// NoteStatList lists the stats, the most useful first.
func (s *State) NoteStatList() []*NoteStat {
	out := make([]*NoteStat, 0, len(s.NoteStats))
	for _, st := range s.NoteStats {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Net() != out[j].Net() {
			return out[i].Net() > out[j].Net()
		}
		return strings.Compare(out[i].ID, out[j].ID) < 0
	})
	return out
}
