package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestTurboFlags(t *testing.T) {
	cases := []struct {
		kind, model, effort, mode string
		want                      string
	}{
		{"agy", "gemini-4-neon-high", "", "bypass", " --model 'gemini-4-neon-high' --dangerously-skip-permissions"},
		{"agy", "", "", "auto", " --mode 'auto'"},
		{"agy", "", "", "accept-edits", " --mode 'accept-edits'"},
		{"claude", "opus", "high", "bypass", " --model 'opus' --effort 'high' --dangerously-skip-permissions"},
		{"claude", "", "", "auto", claudeAllowed("auto") + " --permission-mode 'auto'"},
		{"codex", "gpt-5-codex", "", "bypass", " --model 'gpt-5-codex' --dangerously-bypass-approvals-and-sandbox"},
		{"codex", "", "", "auto", " -a never"},
	}
	for _, tc := range cases {
		if err := checkSpec(tc.kind, tc.model, tc.effort, tc.mode); err != nil {
			t.Fatalf("checkSpec(%q,%q,%q,%q): %v", tc.kind, tc.model, tc.effort, tc.mode, err)
		}
		if got := flags(tc.kind, tc.model, tc.effort, tc.mode); got != tc.want {
			t.Errorf("flags(%q,%q,%q,%q) = %q, want %q", tc.kind, tc.model, tc.effort, tc.mode, got, tc.want)
		}
	}
}

func TestIsInRegisteredProject(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projRoot := t.TempDir()
	wtDir := filepath.Join(projRoot, ".tofu", "worktrees", "coder-1")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()

	if err := st.UpsertProject(ctx, store.Project{ID: "demo", Name: "Demo", Root: projRoot, Source: "api"}); err != nil {
		t.Fatal(err)
	}

	reg := New(Deps{Store: st, Mux: mux.NewFake()})
	if !reg.isInRegisteredProject(ctx, projRoot) {
		t.Error("expected project root itself to be inside registered project")
	}
	if !reg.isInRegisteredProject(ctx, wtDir) {
		t.Error("expected .tofu/worktrees subdir to be inside registered project")
	}
	if reg.isInRegisteredProject(ctx, outside) {
		t.Error("expected unrelated folder outside project to be rejected")
	}
	if reg.isInRegisteredProject(ctx, "") {
		t.Error("expected empty cwd to be rejected")
	}
}

func TestAutoTrustRegisteredProjectOnce(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projRoot := t.TempDir()
	if err := st.UpsertProject(ctx, store.Project{ID: "demo", Name: "Demo", Root: projRoot, Source: "api"}); err != nil {
		t.Fatal(err)
	}
	fake := mux.NewFake()
	now := time.Unix(1_700_000_000, 0)
	reg := New(Deps{
		Store:             st,
		Mux:               fake,
		Commands:          map[string]string{"agy": "agy"},
		Now:               func() time.Time { return now },
		AutoTrustProjects: func() bool { return true },
	})

	view, err := reg.Create(ctx, CreateOpts{Project: "demo", Agent: "agy", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	a := view.Agents[0]

	trustScreen := strings.Join([]string{
		"Accessing workspace:",
		"",
		projRoot,
		"",
		"Do you trust the contents of this project?",
		"",
		"> Yes, I trust this folder",
		"  No, exit",
		"",
		"  ↑/↓ Navigate · enter Confirm",
	}, "\n")
	fake.Draw(a.MuxSession, func(input []string) string {
		for _, in := range input {
			if in == "key:Enter" {
				return "ready\n> "
			}
		}
		return trustScreen
	})

	reg.mu.Lock()
	tr, err := reg.trackOf(ctx, a)
	if err != nil {
		reg.mu.Unlock()
		t.Fatal(err)
	}
	reg.watchScreen(ctx, a, tr)
	firstFlag := reg.autoTrusted[a.ID]
	// Second tick while screen hasn't cleared yet must NOT fire again.
	reg.watchScreen(ctx, a, tr)
	reg.mu.Unlock()

	if !firstFlag {
		t.Fatal("expected autoTrusted to be recorded for registered project")
	}

	deadline := time.Now().Add(2 * time.Second)
	var input []string
	for time.Now().Before(deadline) {
		if p, ok := fake.Get(a.MuxSession); ok && len(p.Input) > 0 {
			input = p.Input
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(input) == 0 || input[len(input)-1] != "key:Enter" {
		t.Fatalf("expected key:Enter confirmation, got %v", input)
	}
}
