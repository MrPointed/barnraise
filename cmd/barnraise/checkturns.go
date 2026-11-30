package main

import (
	"runtime"
	"sync"

	"github.com/leandrodaf/barnraise/internal/adapters/out/checks"
)

var (
	checkTurnsOnce sync.Once
	checkTurns     *checks.Turns
)

// turns is the machine's one bound on local check runs at once, shared by
// every project's runner: a quarter of the CPUs, at least two. Checks keep
// their own pools (one-more-bastion's uses half the CPUs), so a few at once
// already fill the machine; more only stretch each one past its timeouts.
func (d *daemon) turns() *checks.Turns {
	checkTurnsOnce.Do(func() {
		checkTurns = checks.NewTurns(checksAtOnce, 0)
	})
	return checkTurns
}

func checksAtOnce() int { return max(2, runtime.NumCPU()/4) }
