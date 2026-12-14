//go:build integration

package mux

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Runs against the real psmux/tmux on the throwaway server "tofu-test".
func TestRealBackend(t *testing.T) {
	ctx := context.Background()
	b, err := New(Options{ServerName: "tofu-test", ConfigDir: t.TempDir()})
	if err != nil {
		t.Skip(err)
	}
	if err := b.EnsureServer(ctx); err != nil {
		t.Fatal(err)
	}
	requireEmptyServer(t, b)

	p, err := b.NewSession(ctx, NewSessionOpts{
		Session: "tofu-it-abc123", Window: "shell-abc123", Cwd: t.TempDir(),
		Env: map[string]string{"TOFU_SESSION_ID": "01IT"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.PaneID, "%") || p.SessionName != "tofu-it-abc123" || p.WindowName != "shell-abc123" {
		t.Fatalf("new pane: %+v", p)
	}

	time.Sleep(1500 * time.Millisecond) // let the login shell start
	if err := b.SendText(ctx, p.SessionName, `echo "id=$TOFU_SESSION_ID;x"`); err != nil {
		t.Fatal(err)
	}
	if err := b.SendKeys(ctx, p.SessionName, "Enter"); err != nil {
		t.Fatal(err)
	}
	var screen string
	for i := 0; i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		if screen, err = b.Capture(ctx, p.SessionName, 50); err == nil && strings.Contains(screen, "id=01IT;x") {
			break
		}
	}
	if !strings.Contains(screen, "id=01IT;x") {
		t.Fatalf("env/text not seen in capture:\n%s", screen)
	}

	// Text that looks like an option or ends a command must arrive as it is.
	for _, text := range []string{"-n lead", "-- two", "tail;", `back\slash\n`, "ñandú 🍜"} {
		b.SendText(ctx, p.SessionName, "echo '")
		if err := b.SendText(ctx, p.SessionName, text); err != nil {
			t.Fatal(err)
		}
		b.SendText(ctx, p.SessionName, "' | sed 's/^/got:/'")
		b.SendKeys(ctx, p.SessionName, "Enter")
		for i := 0; i < 20 && !strings.Contains(screen, "got:"+text); i++ {
			time.Sleep(150 * time.Millisecond)
			screen, _ = b.Capture(ctx, p.SessionName, 0)
		}
		if !strings.Contains(screen, "got:"+text) {
			t.Errorf("%q didn't arrive:\n%s", text, screen)
		}
	}

	panes, err := b.ListPanes(ctx)
	if err != nil || len(panes) != 1 || panes[0].PaneID != p.PaneID || panes[0].PID == 0 {
		t.Fatalf("list after create: %+v %v", panes, err)
	}

	if err := b.KillSession(ctx, "tofu-it-abc123"); err != nil {
		t.Fatal(err)
	}
	if err := b.KillSession(ctx, "tofu-it-abc123"); err == nil || !errors.Is(err, ErrNotFound) {
		t.Fatalf("second kill should be not-found, got %v", err)
	}
}

// psmux numbers panes per session, so targeting must use session names.
func TestRealBackendTargetsTheRightSession(t *testing.T) {
	ctx := context.Background()
	b, err := New(Options{ServerName: "tofu-test2", ConfigDir: t.TempDir()})
	if err != nil {
		t.Skip(err)
	}
	b.EnsureServer(ctx)
	requireEmptyServer(t, b)
	for _, s := range []string{"tofu-it-aaaaaa", "tofu-it-bbbbbb"} {
		if _, err := b.NewSession(ctx, NewSessionOpts{Session: s, Window: "shell", Cwd: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(1500 * time.Millisecond)
	b.SendText(ctx, "tofu-it-aaaaaa", "echo marker-for-a")
	b.SendKeys(ctx, "tofu-it-aaaaaa", "Enter")
	time.Sleep(time.Second)
	a, _ := b.Capture(ctx, "tofu-it-aaaaaa", 50)
	other, _ := b.Capture(ctx, "tofu-it-bbbbbb", 50)
	if !strings.Contains(a, "marker-for-a") || strings.Contains(other, "marker-for-a") {
		t.Fatalf("input went to the wrong session\nA:\n%s\nB:\n%s", a, other)
	}
}

// requireEmptyServer refuses to touch a server something else is using,
// then kills it after the test.
func requireEmptyServer(t *testing.T, b Backend) {
	t.Helper()
	panes, err := b.ListPanes(context.Background())
	if err != nil || len(panes) != 0 {
		t.Fatalf("server is in use (%d panes, err %v); not touching it", len(panes), err)
	}
	t.Cleanup(func() { b.(*cli).run(context.Background(), "kill-server") })
}
