package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leandrodaf/barnraise/internal/ports"
)

// A check comparing with main gets its own checkout of main, removed once
// done.
func TestMainCheckoutIsMainAndGoesAway(t *testing.T) {
	e := newEnv(t, withGit(), withFiles(map[string]string{"a.go": "on main\n"}))
	dir, done := e.svc.MainCheckout(e.ctx, "demo", ports.CheckSpec{ItemID: "I-1"})
	if dir == "" || done == nil {
		t.Fatal("no checkout of main")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a.go")); err != nil || string(b) != "on main\n" {
		t.Fatalf("checkout content %q %v", b, err)
	}
	other, done2 := e.svc.MainCheckout(e.ctx, "demo", ports.CheckSpec{ItemID: "I-2"})
	if other == dir {
		t.Fatal("two comparisons share one checkout")
	}
	done()
	done2()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the checkout is removed once done")
	}
}
