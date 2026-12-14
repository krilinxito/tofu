package mux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// cli implements Backend for any multiplexer that speaks the tmux command
// language (tmux itself and psmux).
type cli struct {
	name     string
	binary   string
	server   string // -L
	confPath string // -f
	conf     string // contents written by EnsureServer
}

func (c *cli) Name() string { return c.name }

func (c *cli) base() []string { return []string{"-L", c.server, "-f", c.confPath} }

func (c *cli) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, c.binary, append(c.base(), args...)...)
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String() + " " + stdout.String())
		if isNotFound(msg) {
			return "", fmt.Errorf("%w: %s", ErrNotFound, msg)
		}
		return "", fmt.Errorf("%s %s: %v: %s", c.name, args[0], err, msg)
	}
	return stdout.String(), nil
}

func isNotFound(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"no server running", "error connecting to", "can't find", "session not found"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func (c *cli) EnsureServer(ctx context.Context) error {
	if _, err := exec.CommandContext(ctx, c.binary, "-V").Output(); err != nil {
		return fmt.Errorf("%s -V: %w", c.binary, err)
	}
	if err := os.MkdirAll(filepath.Dir(c.confPath), 0o700); err != nil {
		return err
	}
	// Rewritten every start so config changes ship with new versions.
	// Only takes effect when the server (re)starts.
	return os.WriteFile(c.confPath, []byte(c.conf), 0o644)
}

const paneFormat = "#{session_id}\t#{window_id}\t#{pane_id}\t#{session_name}\t#{window_name}\t" +
	"#{pane_current_command}\t#{pane_pid}\t#{pane_dead}\t#{window_activity}\t#{pane_width}\t#{pane_height}"

func (c *cli) ListPanes(ctx context.Context) ([]Pane, error) {
	out, err := c.run(ctx, "list-panes", "-a", "-F", paneFormat)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil // no server = no panes
		}
		return nil, err
	}
	return parsePanes(out), nil
}

// parsePanes is loose: short lines are skipped, bad numbers become 0.
func parsePanes(out string) []Pane {
	var panes []Pane
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 5 || f[2] == "" {
			continue
		}
		for len(f) < 11 {
			f = append(f, "")
		}
		panes = append(panes, Pane{
			SessionID: f[0], WindowID: f[1], PaneID: f[2], SessionName: f[3], WindowName: f[4],
			CurrentCommand: f[5], PID: atoi(f[6]), Dead: f[7] == "1", Activity: int64(atoi(f[8])),
			Width: atoi(f[9]), Height: atoi(f[10]),
		})
	}
	return panes
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func (c *cli) NewSession(ctx context.Context, o NewSessionOpts) (Pane, error) {
	args := []string{"new-session", "-d", "-s", o.Session, "-n", o.Window, "-P", "-F", paneFormat}
	if o.Cwd != "" {
		args = append(args, "-c", o.Cwd)
	}
	keys := make([]string, 0, len(o.Env))
	for k := range o.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+o.Env[k])
	}
	if o.Command != "" {
		args = append(args, o.Command)
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return Pane{}, err
	}
	panes := parsePanes(out)
	if len(panes) == 0 {
		return Pane{}, fmt.Errorf("%s new-session: unexpected output %q", c.name, out)
	}
	return panes[0], nil
}

func (c *cli) KillSession(ctx context.Context, session string) error {
	_, err := c.run(ctx, "kill-session", "-t", session)
	return err
}

func (c *cli) SendKeys(ctx context.Context, target string, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := c.run(ctx, append([]string{"send-keys", "-t", target}, keys...)...)
	return err
}

func (c *cli) SendText(ctx context.Context, target, text string) error {
	if text == "" {
		return nil
	}
	if c.name == "tmux" && strings.HasSuffix(text, ";") {
		text = text[:len(text)-1] + `\;` // tmux ends a command at a trailing ';'
	}
	_, err := c.run(ctx, "send-keys", "-t", target, "-l", "--", text)
	return err
}

func (c *cli) Capture(ctx context.Context, target string, history int) (string, error) {
	args := []string{"capture-pane", "-p", "-t", target}
	if history > 0 {
		args = append(args, "-S", "-"+strconv.Itoa(history))
	}
	return c.run(ctx, args...)
}

func (c *cli) AttachCommand(session string) []string {
	return append([]string{c.binary}, append(c.base(), "attach-session", "-t", session)...)
}
