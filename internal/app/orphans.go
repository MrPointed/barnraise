package app

import (
	"time"

	"github.com/leandrodaf/barnraise/internal/ports"
)

// SweepOrphans ends the work a previous daemon left running in Barnraise's
// worktrees: a check's process group that outlived a restart (its leader
// re-parented to init or the user's systemd) keeps holding what the project
// gives one run at a time, a check slot, a build lock, the emulator, and the
// checks asked again after the restart wait for it forever (nobira's I-73 and
// I-48 checks stood still for two hours). Only leaders started before this
// daemon, whose parent is gone (or is this daemon, which exec'd over the
// previous one and never started them), and that work in a worktree are
// ended; a person's shell or editor there has another living parent. kill ends a process
// group by its leader's pid; nil does nothing (no groups on this platform).
func (s *Service) SweepOrphans(started time.Time, self int, kill func(pid int) error) []string {
	h := s.d.Host
	if h == nil || kill == nil {
		return nil
	}
	list, err := h.Processes(nil)
	if err != nil {
		return nil
	}
	byPID := make(map[int]ports.Proc, len(list))
	for _, p := range list {
		byPID[p.PID] = p
	}
	var ended []string
	for _, p := range list {
		if !p.StartedAt.Before(started) {
			continue
		}
		parent, alive := byPID[p.PPID]
		// A daemon that restarts by exec keeps its pid: what its previous
		// self started is still its child, though this one never ran it.
		orphan := p.PPID <= 1 || !alive || parent.Name == "systemd" || p.PPID == self
		if !orphan {
			continue
		}
		owner := s.ownerDir(h.Cwd(p.PID))
		if owner == "" {
			continue
		}
		if kill(p.PID) == nil {
			ended = append(ended, p.Name+" in "+owner)
		}
	}
	return ended
}
