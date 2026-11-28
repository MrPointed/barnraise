//go:build windows

package main

import (
	"context"
	"log/slog"
)

// dumpStacksOnSignal: Windows has no SIGUSR1.
func dumpStacksOnSignal(context.Context, *slog.Logger, string) {}
