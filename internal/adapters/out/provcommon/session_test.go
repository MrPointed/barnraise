package provcommon

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/leandrodaf/barnraise/internal/ports"
)

// errLineParser reports a line starting with "ERR " as the tool's error.
type errLineParser struct{}

func (errLineParser) Parse(line []byte) []ports.ProviderEvent {
	if t, ok := strings.CutPrefix(string(line), "ERR "); ok {
		return []ports.ProviderEvent{{Kind: ports.PEError, Text: t, IsError: true}}
	}
	return nil
}
func (errLineParser) Finish(int, string) []ports.ProviderEvent { return nil }
func (errLineParser) Result() ports.SessionResult              { return ports.SessionResult{} }

// A CLI that streams JSON says why it failed in its output, with nothing on
// stderr: the error names that reason instead of "exit code 1: " (the
// triage before one-more-bastion I-144 failed with no reason at all).
func TestExitErrorCarriesTheReasonFromTheOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	s, err := Start(context.Background(), exec.Command("sh", "-c", "echo 'ERR Invalid API key'; exit 1"), errLineParser{}, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for range s.Events() {
	}
	_, werr := s.Wait()
	if werr == nil || !strings.Contains(werr.Error(), "exit code 1: Invalid API key") {
		t.Fatalf("err = %v", werr)
	}
}
