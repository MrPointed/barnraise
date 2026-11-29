//go:build unix

package main

import (
	"syscall"
	"time"
)

// daemonStarted is when this process started (or was exec'd into): work
// in the worktrees older than it belongs to a previous daemon.
var daemonStarted = time.Now()

// killGroup ends the process group led by pid; it fails, and nothing is
// ended, when pid leads no group.
func killGroup(pid int) error { return syscall.Kill(-pid, syscall.SIGKILL) }
