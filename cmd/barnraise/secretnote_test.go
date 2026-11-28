package main

import (
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/adapters/out/secretscan"
)

func TestFindingsNoteCountsTheRest(t *testing.T) {
	var fs []secretscan.Finding
	for range 25 {
		fs = append(fs, secretscan.Finding{File: "f", Line: 1, Rule: "r", Redacted: "x***"})
	}
	got := findingsNote(fs)
	if strings.Count(got, "f:1 r") != 10 || !strings.HasSuffix(got, "and 15 more") {
		t.Fatalf("%q", got)
	}
	if got := findingsNote(fs[:2]); got != "f:1 r x***; f:1 r x***" {
		t.Fatalf("%q", got)
	}
}
