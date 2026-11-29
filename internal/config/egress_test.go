package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadEgressYAML(t *testing.T, policy string) (string, error) {
	t.Helper()
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, FileName), []byte("project: demo\npolicy:\n"+policy), 0o644)
	cfg, err := Load(root)
	if err != nil {
		return "", err
	}
	return strings.Join(cfg.Egress.Inspect, ",") + "|" + map[bool]string{true: "scoped", false: "open"}[cfg.Egress.RepoScope] + "|" +
		strings.Join(cfg.Policy.AllowHosts[len(cfg.Policy.AllowHosts)-1:], ","), nil
}

func TestPolicyEgress(t *testing.T) {
	got, err := loadEgressYAML(t, "  allow_hosts: [example.com]\n")
	if err != nil || got != "|scoped|example.com" {
		t.Fatal(got, err)
	}
	got, err = loadEgressYAML(t, "  allow_hosts: [\"POST api.github.com/repos/{project-repo}/**\"]\n  egress:\n    inspect: [paste.example, \"*.hooks.example\"]\n    repo_scope: false\n")
	if err != nil || got != "paste.example,*.hooks.example|open|POST api.github.com/repos/{project-repo}/**" {
		t.Fatal(got, err)
	}
	if _, err := loadEgressYAML(t, "  allow_hosts: [\"BREW x.example/y\"]\n"); err == nil || !strings.Contains(err.Error(), "policy.allow_hosts") {
		t.Fatal(err)
	}
	if _, err := loadEgressYAML(t, "  egress:\n    inspect: [\"GET x.example/y\"]\n"); err == nil || !strings.Contains(err.Error(), "policy.egress.inspect") {
		t.Fatal(err)
	}
}

// file_budget turns on the line budget; grow defaults to the few lines
// that wire a new file in.
func TestPolicyFileBudget(t *testing.T) {
	c, err := Compile(t.TempDir(), []byte("policy:\n  file_budget: { lines: 600, exempt: [\"docs/**\"] }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if b := c.FileBudget; b.Lines != 600 || b.Grow != 15 || len(b.Exempt) != 1 {
		t.Fatalf("budget %+v", b)
	}
	if c, _ := Compile(t.TempDir(), []byte("policy:\n  file_budget: { lines: 400, grow: 0 }\n")); c.FileBudget.Grow != 0 {
		t.Fatalf("grow 0 was not kept: %+v", c.FileBudget)
	}
	c, err = Compile(t.TempDir(), []byte("policy:\n  file_budget: { lines: 600, since: \"2026-11-29T11:00:00-03:00\" }\n"))
	if err != nil || c.FileBudget.Since.IsZero() {
		t.Fatalf("since: %+v %v", c.FileBudget, err)
	}
	if _, err := Compile(t.TempDir(), []byte("policy:\n  file_budget: { lines: 600, since: yesterday }\n")); err == nil {
		t.Fatal("a since that is no date was accepted")
	}
	if c, _ := Compile(t.TempDir(), []byte("language: en\n")); c.FileBudget.Lines != 0 {
		t.Fatal("on without being asked")
	}
}
