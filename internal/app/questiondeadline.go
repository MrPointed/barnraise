package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// decideOverdueQuestions answers, with its recommended option, every open
// question older than questions.decide_after: an item never waits for the
// owner longer than the owner said it may. Q-124 held I-76 three hours
// because the autopilot had no account with room to think it over.
// A housekeeping duty: one machine of the cluster does it.
func (s *Service) decideOverdueQuestions(ctx context.Context, p *Project, now time.Time) {
	after := p.Cfg().Questions.DecideAfter
	if after <= 0 {
		return
	}
	snap := p.Snapshot()
	ids := make([]string, 0, len(snap.Questions))
	for id := range snap.Questions {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		q := snap.Questions[id]
		if q.Answer != "" || q.AskedAt.IsZero() || now.Sub(q.AskedAt) < after {
			continue
		}
		if leftToOwner(snap, q.ID, q.AskedAt) {
			// The autopilot found that only the owner can do it (an account,
			// an access, money): taking an option would only pretend it was done.
			continue
		}
		label := q.Recommended()
		if label == "" && len(q.Options) > 0 {
			label = q.Options[0].Label
		}
		if label == "" {
			continue
		}
		note := fmt.Sprintf("Decided by default: nobody answered in %s (questions.decide_after), so the recommended option was taken.", after)
		if _, err := s.Answer(ctx, p.Name, System(), id, label, note); err != nil {
			s.d.Log.Warn("decide an overdue question", "project", p.Name, "question", id, "err", err)
			continue
		}
		s.d.Log.Info("question decided by default", "project", p.Name, "question", id, "option", label, "after", after)
	}
}

// leftToOwner reports whether the autopilot left a question to the owner
// after it was asked.
func leftToOwner(snap *domain.State, thread string, since time.Time) bool {
	for _, m := range snap.Discussions[thread] {
		if m.LeftToOwner && !m.At.Before(since) {
			return true
		}
	}
	return false
}
