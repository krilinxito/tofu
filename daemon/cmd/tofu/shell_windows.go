//go:build windows

package main

import (
	"context"
	"os/exec"
	"syscall"

	"github.com/krilinxito/tofu/daemon/internal/mux"
)

// agentShell runs a command line like the agent does on Windows: Claude Code
// uses Git Bash, agy uses cmd.
func agentShell(ctx context.Context, kind, command string) *exec.Cmd {
	if sh := mux.PaneShell(); kind == "claude" && sh != "" {
		return exec.CommandContext(ctx, sh, "-c", command)
	}
	cmd := exec.CommandContext(ctx, "cmd.exe")
	// cmd.exe doesn't follow Go's quoting rules, so pass the line as it is.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + command + `"`}
	return cmd
}
