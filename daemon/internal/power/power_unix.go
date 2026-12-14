//go:build !windows

package power

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"syscall"
)

// child holds the request with a helper program that runs as long as it's
// needed: systemd-inhibit (Linux) or caffeinate (macOS).
type child struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	done chan struct{}
}

func New() Inhibitor { return &child{} }

func argv() []string {
	pid := strconv.Itoa(os.Getpid())
	if runtime.GOOS == "darwin" {
		return []string{"caffeinate", "-i", "-w", pid}
	}
	// tail --pid ends with the daemon, even if it crashes.
	return []string{"systemd-inhibit", "--what=sleep:idle", "--who=Tofu", "--why=Agents are working", "--mode=block",
		"tail", "--pid=" + pid, "-f", "/dev/null"}
}

func (c *child) Hold() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd != nil {
		select {
		case <-c.done: // it died: start another
		default:
			return nil
		}
	}
	a := argv()
	cmd := exec.Command(a[0], a[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // so its own child stops with it
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("keep awake needs %s: %w", a[0], err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	c.cmd, c.done = cmd, done
	return nil
}

func (c *child) Release() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd != nil {
		syscall.Kill(-c.cmd.Process.Pid, syscall.SIGTERM)
		<-c.done
		c.cmd, c.done = nil, nil
	}
	return nil
}
