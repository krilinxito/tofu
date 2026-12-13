package mux

import (
	"strings"
	"testing"
)

func TestParsePanes(t *testing.T) {
	// Real psmux 3.4.0 output shape (tabs), CRLF line endings, plus junk.
	out := "$0\t@1\t%1\ttofu-p0\tbash\tbash\t5012\t0\t1797140406\t120\t40\r\n" +
		"$0\t@2\t%5\ttofu-p0-a1b2c3\tclaude-a1b2c3\tclaude\tnotanumber\t1\t\r\n" +
		"garbage line\n" +
		"\n" +
		"$3\t@4\t%9\tshort\tw\n"
	got := parsePanes(out)
	if len(got) != 3 {
		t.Fatalf("want 3 panes, got %d: %+v", len(got), got)
	}
	p := got[0]
	if p.PaneID != "%1" || p.PID != 5012 || p.Dead || p.Activity != 1797140406 || p.Width != 120 || p.Height != 40 {
		t.Fatalf("pane 0: %+v", p)
	}
	if got[1].PID != 0 || !got[1].Dead || got[1].CurrentCommand != "claude" {
		t.Fatalf("pane 1: %+v", got[1])
	}
	if got[2].WindowName != "w" || got[2].CurrentCommand != "" {
		t.Fatalf("pane 2: %+v", got[2])
	}
}

func TestIsNotFound(t *testing.T) {
	for _, m := range []string{
		`psmux: no server running on C:\Users\x\.psmux (-L tofu-test)`,
		"no server running on /tmp/tmux-1000/tofu",
		"error connecting to /tmp/tmux-1000/tofu (No such file or directory)",
		"can't find session: tofu-x",
		"psmux: can't find window: agy-bbbbbb",
	} {
		if !isNotFound(m) {
			t.Errorf("not detected: %q", m)
		}
	}
	if isNotFound("exec: \"psmux\": executable file not found in %PATH%") {
		t.Error("missing binary must not look like an empty server")
	}
}

func TestConf(t *testing.T) {
	c := confFor("tmux")
	for _, want := range []string{"history-limit 50000", "window-size latest", "mouse on", "escape-time 10", "status off", "tmux-256color"} {
		if !strings.Contains(c, want) {
			t.Errorf("tmux conf missing %q", want)
		}
	}
	if strings.Contains(confFor("psmux"), "default-terminal") {
		t.Error("psmux sets TERM itself")
	}
}

func TestAttachCommand(t *testing.T) {
	c := &cli{name: "psmux", binary: "psmux.exe", server: "tofu", confPath: "C:/x/mux.conf"}
	got := strings.Join(c.AttachCommand("tofu-p-abc123"), " ")
	if got != "psmux.exe -L tofu -f C:/x/mux.conf attach-session -t tofu-p-abc123" {
		t.Fatal(got)
	}
}
