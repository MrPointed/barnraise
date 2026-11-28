//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteStacksListsGoroutines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "stacks.txt")
	if err := writeStacks(path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "goroutine ") || !strings.Contains(string(b), "TestWriteStacksListsGoroutines") {
		t.Fatalf("stacks: %v\n%.300s", err, b)
	}
}
