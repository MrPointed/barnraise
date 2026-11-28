//go:build unix

package cli

import (
	"os/exec"
	"syscall"
)

// detach starts cmd in its own session, so it outlives this terminal.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// terminate asks the process to stop.
func terminate(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
