//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// createNoWindow gives the daemon a console nobody sees. Without any, each
// program it runs would open a window of its own.
const createNoWindow = 0x08000000

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP}
}
