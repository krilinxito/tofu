package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/api"
)

const (
	startWait = 25 * time.Second
	stopWait  = 10 * time.Second
	maxLog    = 1 << 20
)

// local is how the desktop app reaches this device's daemon.
type local struct {
	URL     string `json:"url"`
	Token   string `json:"token"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// runStart makes sure the daemon is running, in the background. With --json
// it prints how to reach it, for the desktop app (ADR 0011).
func runStart(args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return errors.New("usage: tofu start")
	}
	e, err := loadEnv()
	if err != nil {
		return err
	}
	if !listening(e.cfg.Listen) {
		if err := startDaemon(e); err != nil {
			return err
		}
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	c.http.Timeout = 5 * time.Second
	var d api.DeviceInfo
	if err := c.do("GET", "/device", nil, &d); err != nil {
		return fmt.Errorf("something else is using %s: %w", e.cfg.Listen, err)
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(local{URL: e.cfg.APIURL(), Token: c.token, Name: d.Name, Version: d.Version})
	}
	fmt.Println("tofu is running at", e.cfg.APIURL())
	return nil
}

func runStop(args []string) error {
	if len(args) > 0 {
		return errors.New("usage: tofu stop")
	}
	e, c, err := connect()
	if err != nil {
		return err
	}
	if !listening(e.cfg.Listen) {
		fmt.Println("tofu isn't running")
		return nil
	}
	if err := c.do("POST", "/stop", nil, nil); err != nil {
		return err
	}
	for t := time.Now(); time.Since(t) < stopWait; time.Sleep(100 * time.Millisecond) {
		if !listening(e.cfg.Listen) {
			fmt.Println("tofu stopped; agents keep running")
			return nil
		}
	}
	return errors.New("the daemon didn't stop")
}

func listening(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// startDaemon runs this same program as the daemon, on its own: it outlives
// whoever started it. Its output goes to daemon.log in the data folder.
func startDaemon(e *env) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.dataDir, 0o700); err != nil {
		return err
	}
	log := filepath.Join(e.dataDir, "daemon.log")
	if st, err := os.Stat(log); err == nil && st.Size() > maxLog {
		os.Rename(log, log+".old")
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	from, err := f.Seek(0, 2)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "daemon")
	cmd.Dir = e.dataDir // not the caller's folder, which couldn't be deleted
	cmd.Stdout, cmd.Stderr = f, f
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	for t := time.Now(); time.Since(t) < startWait; {
		if listening(e.cfg.Listen) {
			return nil
		}
		select {
		case <-ended:
			return errors.New(lastLine(log, from))
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("the daemon is taking too long to start; see %s", log)
}

// lastLine is what the daemon said before it gave up.
func lastLine(log string, from int64) string {
	b, err := os.ReadFile(log)
	if err == nil && from <= int64(len(b)) {
		lines := strings.Split(strings.TrimSpace(string(b[from:])), "\n")
		if s := strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "tofu: "); s != "" {
			return s
		}
	}
	return "the daemon stopped right after starting; see " + log
}
