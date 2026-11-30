package checks

import (
	"context"
	"sync"
	"time"
)

// Turns bounds how many local check runs one machine runs at once, across
// every project. Without it one-more-bastion ran five full checks side by
// side on 12 CPUs (each with its own pool of half the CPUs, load 38): its
// slowest test file, 97 s alone, passed the 300 s per-file timeout in 83
// of 150 runs, and the merge queue spent 1h30 retrying one batch. Runs
// past the limit wait their turn, the merge queue's first (it is what
// lands work). No run waits longer than maxWait: past it, it starts anyway,
// so an agent's verify never outlives its shell timeout because of the
// wait.
type Turns struct {
	mu      sync.Mutex
	limit   func() int
	maxWait time.Duration
	running int
	queue   []*turnWaiter
}

type turnWaiter struct {
	urgent bool
	ready  chan struct{}
}

// NewTurns returns turns that lets limit() runs at once (at least 1) and
// makes none wait more than maxWait (0 = 5 minutes).
func NewTurns(limit func() int, maxWait time.Duration) *Turns {
	if maxWait <= 0 {
		maxWait = 5 * time.Minute
	}
	return &Turns{limit: limit, maxWait: maxWait}
}

func (g *Turns) max() int {
	if n := g.limit(); n > 0 {
		return n
	}
	return 1
}

// Acquire waits for a turn and returns its release. urgent runs (the merge
// queue's) pass every waiting run that is not urgent. A nil Turns never waits.
func (g *Turns) Acquire(ctx context.Context, urgent bool) (release func(), err error) {
	if g == nil {
		return func() {}, nil
	}
	g.mu.Lock()
	if g.running < g.max() && len(g.queue) == 0 {
		g.running++
		g.mu.Unlock()
		return g.releaseOnce(), nil
	}
	w := &turnWaiter{urgent: urgent, ready: make(chan struct{})}
	at := len(g.queue)
	if urgent {
		at = 0
		for at < len(g.queue) && g.queue[at].urgent {
			at++
		}
	}
	g.queue = append(g.queue, nil)
	copy(g.queue[at+1:], g.queue[at:])
	g.queue[at] = w
	g.mu.Unlock()

	timer := time.NewTimer(g.maxWait)
	defer timer.Stop()
	select {
	case <-w.ready:
		return g.releaseOnce(), nil
	case <-timer.C:
		// Waited long enough: run past the limit rather than not at all.
		if g.leave(w) {
			g.mu.Lock()
			g.running++
			g.mu.Unlock()
		}
		return g.releaseOnce(), nil
	case <-ctx.Done():
		if !g.leave(w) {
			g.release() // the turn came as the context ended
		}
		return nil, ctx.Err()
	}
}

// leave takes w out of the queue; false when it already had its turn.
func (g *Turns) leave(w *turnWaiter) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, q := range g.queue {
		if q == w {
			g.queue = append(g.queue[:i], g.queue[i+1:]...)
			return true
		}
	}
	return false
}

func (g *Turns) releaseOnce() func() {
	var once sync.Once
	return func() { once.Do(g.release) }
}

func (g *Turns) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running > 0 {
		g.running--
	}
	for len(g.queue) > 0 && g.running < g.max() {
		w := g.queue[0]
		g.queue = g.queue[1:]
		g.running++
		close(w.ready)
	}
}

// Waiting is how many runs wait for a turn now.
func (g *Turns) Waiting() int {
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.queue)
}
