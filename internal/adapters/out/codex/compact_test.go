package codex

import (
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/ports"
)

func TestContextWindowBecomesTheCompactLimit(t *testing.T) {
	p := New(Options{})
	args, _ := p.Args(ports.SessionSpec{Workdir: "/w", ContextWindow: 200_000, CompactAtPct: 75}, "")
	if !strings.Contains(strings.Join(args, " "), "model_auto_compact_token_limit=150000") {
		t.Fatalf("%v", args)
	}
	args, _ = p.Args(ports.SessionSpec{Workdir: "/w"}, "")
	if strings.Contains(strings.Join(args, " "), "model_auto_compact_token_limit") {
		t.Fatalf("no window, the CLI's own: %v", args)
	}
}
