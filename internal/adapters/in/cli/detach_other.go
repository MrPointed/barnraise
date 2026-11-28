//go:build !unix

package cli

import (
	"os"
	"os/exec"
)

// detach does nothing where there are no unix sessions.
func detach(*exec.Cmd) {}

// terminate stops the process; there is no SIGTERM to ask nicely with.
func terminate(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
