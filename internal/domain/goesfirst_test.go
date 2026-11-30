package domain

import (
	"testing"
	"time"
)

func TestGoesFirstPriorityThenAge(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	oldP2 := &Item{ID: "I-231", Priority: P2, CreatedAt: t0}
	newP0 := &Item{ID: "I-232", Priority: P0, CreatedAt: t0.Add(time.Hour)}
	if !GoesFirst(newP0, oldP2) || GoesFirst(oldP2, newP0) {
		t.Fatal("the P0 must go before the older P2")
	}
	newP2 := &Item{ID: "I-240", Priority: P2, CreatedAt: t0.Add(time.Hour)}
	if !GoesFirst(oldP2, newP2) || GoesFirst(newP2, oldP2) {
		t.Fatal("same priority: the older goes first")
	}
	twin := &Item{ID: "I-230", Priority: P2, CreatedAt: t0}
	if !GoesFirst(twin, oldP2) || GoesFirst(oldP2, twin) {
		t.Fatal("same priority and age: the id decides, one way only")
	}
}
