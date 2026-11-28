package config

import (
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
)

func TestSessionContextWindow(t *testing.T) {
	plain, err := Compile(t.TempDir(), []byte("project: x\n"))
	if err != nil {
		t.Fatal(err)
	}
	if plain.Budget.ContextWindow != domain.DefaultContextWindow || plain.Budget.CompactAtPct != domain.DefaultCompactAtPct {
		t.Fatalf("defaults %+v", plain.Budget)
	}
	off, err := Compile(t.TempDir(), []byte("budget: { context_window: 0, compact_at: 90% }\n"))
	if err != nil || off.Budget.ContextWindow != 0 || off.Budget.CompactAtPct != 90 {
		t.Fatalf("off %+v %v", off.Budget, err)
	}
	if _, err := Compile(t.TempDir(), []byte("budget: { context_window: 1000 }\n")); err == nil || !strings.Contains(err.Error(), "too small") {
		t.Fatalf("tiny window: %v", err)
	}
}
