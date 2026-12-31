//go:build !windows

// Package hostcmd creates background commands without opening a terminal on Windows.
package hostcmd

import (
	"context"
	"os/exec"
)

func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
