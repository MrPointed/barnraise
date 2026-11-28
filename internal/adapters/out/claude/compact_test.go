package claude

import (
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/ports"
)

func TestContextWindowCompactsTheSession(t *testing.T) {
	p := New(Options{})
	env := p.Env(ports.SessionSpec{ContextWindow: 200_000, CompactAtPct: 75})
	if v, _ := env.Get("CLAUDE_CODE_AUTO_COMPACT_WINDOW"); v != "200000" {
		t.Fatalf("window %q", v)
	}
	if v, _ := env.Get("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"); v != "75" {
		t.Fatalf("pct %q", v)
	}
	own := p.Env(ports.SessionSpec{ContextWindow: 200_000, Env: map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "400000"}})
	if v, _ := own.Get("CLAUDE_CODE_AUTO_COMPACT_WINDOW"); v != "400000" {
		t.Fatalf("the project's value wins: %q", v)
	}
	if _, set := p.Env(ports.SessionSpec{}).Get("CLAUDE_CODE_AUTO_COMPACT_WINDOW"); set {
		t.Fatal("no window, the CLI's own")
	}
	long := p.Env(ports.SessionSpec{CommandTimeout: 100 * time.Minute})
	if v, _ := long.Get("BASH_DEFAULT_TIMEOUT_MS"); v != "6000000" {
		t.Fatalf("a check runs in one command: %q", v)
	}
	if v, _ := long.Get("BASH_MAX_TIMEOUT_MS"); v != "6000000" {
		t.Fatalf("max %q", v)
	}
}
