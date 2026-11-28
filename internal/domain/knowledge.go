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
	// Rating is the agent's verdict once given: useful, unhelpful (not
	// needed this time), wrong, or "".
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
	NoteID string `json:"note_id"`
	ItemID string `json:"item_id"`
	Agent  string `json:"agent"`
	Useful bool   `json:"useful"`
	// Wrong: not just unneeded this time, but wrong or outdated.
	Wrong bool   `json:"wrong,omitempty"`
	Why   string `json:"why,omitempty"`
	Via   string `json:"via,omitempty"` // the path step that reached it
	// Step is the item's step whose prompt gave it.
	Step string    `json:"step,omitempty"`
	At   time.Time `json:"at"`
}

// NoteStat is a note's standing from its use.
type NoteStat struct {
	ID         string `json:"id"`
	Considered int    `json:"considered"`
	Picked     int    `json:"picked"`
	Useful     int    `json:"useful"`
	Unhelpful  int    `json:"unhelpful"` // not needed by the step that got it
	Wrong      int    `json:"wrong,omitempty"`
	// WrongItems are the items whose agents found it wrong.
	WrongItems []string  `json:"wrong_items,omitempty"`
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
	// Steps is how the note did by the item's step that got it: a note can
	// serve whoever implements and not whoever reviews.
	Steps map[string]*StepUse `json:"steps,omitempty"`
	// Reasons are the latest whys agents gave when it did not help.
	Reasons []string `json:"reasons,omitempty"`
}

// Net is useful minus unhelpful ratings.
//
// A step that did not need a note says little about it (the note may well
// be right, only not for that step): three of those weigh one useful. A
// note found wrong weighs twice.
func (s *NoteStat) Net() int {
	if s == nil {
		return 0
	}
	return s.Useful - s.Unhelpful/3 - 2*s.Wrong
}

// Clone copies a stat.
func (s *NoteStat) Clone() *NoteStat {
	c := *s
	c.WrongItems = append([]string(nil), s.WrongItems...)
	c.Reasons = append([]string(nil), s.Reasons...)
	if s.Steps != nil {
		c.Steps = make(map[string]*StepUse, len(s.Steps))
		for k, v := range s.Steps {
			u := *v
			c.Steps[k] = &u
		}
	}
	if s.Paths != nil {
		c.Paths = make(map[string]int, len(s.Paths))
		for k, v := range s.Paths {
			c.Paths[k] = v
		}
	}
	return &c
}

// StepUse is how a note did in one step.
type StepUse struct {
	Useful    int `json:"useful"`
	NotNeeded int `json:"not_needed"`
	Wrong     int `json:"wrong"`
}

// stepMuteAfter: a step that did not need a note this many times, and never
// found it useful, no longer gets it; the other steps still do.
const stepMuteAfter = 3

// MutedFor reports whether a step no longer gets the note.
func (s *NoteStat) MutedFor(step string) bool {
	if s == nil || step == "" {
		return false
	}
	u := s.Steps[step]
	return u != nil && u.Useful == 0 && u.NotNeeded+u.Wrong >= stepMuteAfter
}

// reasonsKept bounds the whys kept per note.
const reasonsKept = 6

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
		switch {
		case r.Useful:
			st.Useful++
			delta = 2
			if r.At.After(st.LastUseful) {
				st.LastUseful = r.At
			}
		case r.Wrong:
			st.Wrong++
			delta = -2
			if r.ItemID != "" && !contains(st.WrongItems, r.ItemID) {
				st.WrongItems = append(st.WrongItems, r.ItemID)
			}
		default:
			st.Unhelpful++
		}
		if r.Step != "" {
			if st.Steps == nil {
				st.Steps = map[string]*StepUse{}
			}
			u := st.Steps[r.Step]
			if u == nil {
				u = &StepUse{}
				st.Steps[r.Step] = u
			}
			switch {
			case r.Useful:
				u.Useful++
			case r.Wrong:
				u.Wrong++
			default:
				u.NotNeeded++
			}
		}
		if !r.Useful && strings.TrimSpace(r.Why) != "" {
			st.Reasons = append(st.Reasons, strings.TrimSpace(r.Why))
			if len(st.Reasons) > reasonsKept {
				st.Reasons = st.Reasons[len(st.Reasons)-reasonsKept:]
			}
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
					switch {
					case r.Useful:
						ret.Hits[j].Rating = "useful"
					case r.Wrong:
						ret.Hits[j].Rating = "wrong"
					default:
						ret.Hits[j].Rating = "unhelpful"
					}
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
//
// There is a margin: one or two steps that did not need a note do not take
// it away. It retires when agents of two different items found it wrong
// (and more found it wrong than useful), or when ten steps did not need it
// and none found it useful.
const (
	retireWrongItems   = 2
	retireNotNeededMin = 10
	retireUnusedAfter  = 45 * 24 * time.Hour
)

// RetireReason says why a note should retire now, "" when it should stay.
func RetireReason(n *Note, st *NoteStat, now time.Time) string {
	if st != nil && st.Retired {
		return ""
	}
	if st != nil && len(st.WrongItems) >= retireWrongItems && st.Wrong > st.Useful {
		return "agents found it wrong or outdated"
	}
	if st != nil && st.Unhelpful >= retireNotNeededMin && st.Useful == 0 {
		return "ten steps did not need it, none found it useful"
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
