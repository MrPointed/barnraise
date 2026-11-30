package hooks

import "github.com/leandrodaf/barnraise/internal/domain"

// PreToolUnlocking is PreTool for a live session whose item the owner may
// unlock files for while it runs. policy.json is fixed when the session
// starts; an answer to the agent's ask_owner adds unlocks in the daemon
// only, and one-more-bastion I-216's agent, told the files were unlocked,
// stayed blocked on them. On a lock refusal, unlocks asks the daemon for
// the item's unlocks now (nil when it cannot tell: the lock holds).
func PreToolUnlocking(in Input, pol *domain.Policy, exists func(string) bool, bin string, unlocks func() []string) PreToolResult {
	res := PreTool(in, pol, exists, bin)
	if res.Decision.Allow || res.Decision.Rule != "locked_existing" || unlocks == nil {
		return res
	}
	more := unlocks()
	if len(more) == 0 {
		return res
	}
	p := *pol
	p.Unlocked = append(append([]string(nil), pol.Unlocked...), more...)
	return PreTool(in, &p, exists, bin)
}
