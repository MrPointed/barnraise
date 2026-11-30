package checks

import (
	"context"
	"testing"
	"time"
)

func TestTurnsBoundsRunsAndLetsUrgentFirst(t *testing.T) {
	g := NewTurns(func() int { return 1 }, time.Minute)
	ctx := context.Background()
	first, err := g.Acquire(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan string, 2)
	go func() {
		rel, _ := g.Acquire(ctx, false)
		order <- "plain"
		rel()
	}()
	waitFor(t, func() bool { return g.Waiting() == 1 })
	go func() {
		rel, _ := g.Acquire(ctx, true)
		order <- "urgent"
		rel()
	}()
	waitFor(t, func() bool { return g.Waiting() == 2 })
	first()
	if a, b := <-order, <-order; a != "urgent" || b != "plain" {
		t.Fatalf("order %s, %s; want urgent first", a, b)
	}
}

func TestTurnsRunsAnywayPastMaxWait(t *testing.T) {
	g := NewTurns(func() int { return 1 }, 20*time.Millisecond)
	hold, _ := g.Acquire(context.Background(), false)
	defer hold()
	rel, err := g.Acquire(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	rel() // twice is harmless
	if g.Waiting() != 0 {
		t.Fatal("the waiter stayed queued")
	}
}

func TestTurnsCancelledWaiterLeaves(t *testing.T) {
	g := NewTurns(func() int { return 0 }, time.Minute) // 0 counts as 1
	hold, _ := g.Acquire(context.Background(), false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := g.Acquire(ctx, false)
		done <- err
	}()
	waitFor(t, func() bool { return g.Waiting() == 1 })
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a cancelled wait returned no error")
	}
	hold()
	rel, err := g.Acquire(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	var nilTurns *Turns
	r, _ := nilTurns.Acquire(context.Background(), true)
	r()
	if nilTurns.Waiting() != 0 {
		t.Fatal("nil Turns waits")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition never held")
}
