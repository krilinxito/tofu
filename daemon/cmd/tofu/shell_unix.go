//go:build !windows

package main

import (
	"context"
	"os/exec"
)

// agentShell runs a command line like the agents do.
func agentShell(ctx context.Context, _, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", command)
}
