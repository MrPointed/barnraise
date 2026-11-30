package hooks

import (
	"encoding/json"
	"testing"

	"github.com/leandrodaf/barnraise/internal/domain"
)

func TestPreToolUnlockingSeesTheOwnersUnlockMidSession(t *testing.T) {
	dir := t.TempDir()
	pol := &domain.Policy{Worktree: dir, LockExisting: []string{"tests/**"}}
	exists := func(string) bool { return true }
	in := Input{HookEventName: "PreToolUse", ToolName: "Edit", ToolInput: json.RawMessage(`{"file_path":"` + dir + `/tests/militia.gd"}`)}

	if res := PreToolUnlocking(in, pol, exists, "", nil); res.Decision.Allow || res.Decision.Rule != "locked_existing" {
		t.Fatalf("without the daemon the lock holds: %+v", res.Decision)
	}
	if res := PreToolUnlocking(in, pol, exists, "", func() []string { return nil }); res.Decision.Allow {
		t.Fatal("nothing unlocked: still refused")
	}
	if res := PreToolUnlocking(in, pol, exists, "", func() []string { return []string{"tests/other.gd"} }); res.Decision.Allow {
		t.Fatal("another file's unlock does not open this one")
	}
	res := PreToolUnlocking(in, pol, exists, "", func() []string { return []string{"tests/militia.gd"} })
	if !res.Decision.Allow {
		t.Fatalf("unlocked by the owner mid-session: %+v", res.Decision)
	}
	if len(pol.Unlocked) != 0 {
		t.Fatal("the session's policy is not changed in place")
	}
	// A refusal for another rule never asks the daemon.
	asked := false
	deny := &domain.Policy{Worktree: dir, DenyWrite: []string{"tests/**"}}
	if res := PreToolUnlocking(in, deny, exists, "", func() []string { asked = true; return []string{"tests/militia.gd"} }); res.Decision.Allow || asked {
		t.Fatal("deny_write is not unlockable")
	}
}
