//go:build !windows

package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"syscall"
	"time"
)

// dumpStacksOnSignal writes every goroutine's stack to a file in the data
// folder when the daemon gets SIGUSR1, and goes on running: a daemon that
// seems stuck can be looked into without stopping the agents working on it
// (`kill -USR1 <pid>`; SIGQUIT also prints the stacks, but ends the daemon).
func dumpStacksOnSignal(ctx context.Context, log *slog.Logger, dataDir string) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGUSR1)
	go func() {
		defer signal.Stop(ch)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ch:
				path := filepath.Join(dataDir, "logs", "stacks-"+time.Now().Format("20060102T150405")+".txt")
				if err := writeStacks(path); err != nil {
					log.Warn("dump the goroutine stacks", "err", err)
					continue
				}
				log.Info("goroutine stacks written", "file", path)
			}
		}
	}()
}

func writeStacks(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return pprof.Lookup("goroutine").WriteTo(f, 2)
}
