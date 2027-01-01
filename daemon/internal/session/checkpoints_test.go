package session

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func initGitProj(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	root := filepath.Join(t.TempDir(), "repo")
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_NOSYSTEM=1", "MSYS_NO_PATHCONV=1",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(root, "app.txt"), []byte("v0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "app.txt")
	run("commit", "-q", "-m", "init")
	return root, run
}

func TestTurnCheckpointsRestoreBackupAndCleanup(t *testing.T) {
	fastKeys(t)
	r, f, st, c := setup(t)
	root, run := initGitProj(t)
	if err := st.UpsertProject(ctx, store.Project{ID: "gitproj", Name: "gitproj", Root: root, Source: store.SourceAPI, VCS: "git"}); err != nil {
		t.Fatal(err)
	}

	v, err := r.Create(ctx, CreateOpts{Project: "gitproj", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	a := v.Agents[0]

	// First message sent before hooks report conversation id -> backfilled later.
	if err := r.Input(ctx, v.ID, a.ID, "Refactor app.txt", true); err != nil {
		t.Fatal(err)
	}
	// Slash commands must not create checkpoints.
	if err := r.Input(ctx, v.ID, a.ID, "/compact", true); err != nil {
		t.Fatal(err)
	}

	// Simulate agent registering and editing app.txt during turn 1.
	c.t = c.t.Add(2 * time.Second)
	if err := r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{
		Conversation: "conv-1",
		Switch:       true,
		Events:       []agent.Event{{Type: agent.Registered}, {Type: agent.Prompted}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra.txt"), []byte("temp\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cps, err := r.ListCheckpoints(ctx, v.ID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cps) != 1 || cps[0].Kind != CheckpointTurn || cps[0].Prompt != "Refactor app.txt" || cps[0].Conversation != "conv-1" {
		t.Fatalf("unexpected checkpoints after turn 1: %+v", cps)
	}
	cp1 := cps[0]

	// Restoring while agent is working must fail with Conflict.
	if _, err := r.RestoreCheckpoint(ctx, v.ID, a.ID, cp1.ID, false); !errors.Is(err, errs.Conflict) {
		t.Fatalf("restore while working: got %v, want Conflict", err)
	}

	// Finish turn 1 -> idle.
	c.t = c.t.Add(2 * time.Second)
	if err := r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{
		Conversation: "conv-1",
		Events:       []agent.Event{{Type: agent.TurnDone}},
	}); err != nil {
		t.Fatal(err)
	}

	// Turn 2 captures v1 + extra.txt before editing to v2.
	c.t = c.t.Add(2 * time.Second)
	if err := r.Input(ctx, v.ID, a.ID, "Add v2", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Preview rewind to cp1 (before turn 1).
	prev, err := r.PreviewCheckpoint(ctx, v.ID, a.ID, cp1.ID)
	if err != nil {
		t.Fatalf("PreviewCheckpoint: %v", err)
	}
	if len(prev.Files) != 2 {
		t.Fatalf("preview files = %+v, want 2", prev.Files)
	}

	// Restore to cp1 with clear=true -> saves backup, restores v0, removes extra.txt, types /clear.
	res, err := r.RestoreCheckpoint(ctx, v.ID, a.ID, cp1.ID, true)
	if err != nil {
		t.Fatalf("RestoreCheckpoint: %v", err)
	}
	if res.Backup == nil || res.Backup.Kind != CheckpointBackup || !res.Cleared {
		t.Fatalf("unexpected restore result: %+v", res)
	}
	if !slices.Equal(res.Restored, []string{"app.txt"}) || !slices.Equal(res.Removed, []string{"extra.txt"}) {
		t.Fatalf("restored=%v removed=%v", res.Restored, res.Removed)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "app.txt")); string(got) != "v0\n" {
		t.Fatalf("app.txt = %q, want v0", got)
	}
	if _, err := os.Stat(filepath.Join(root, "extra.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("extra.txt still exists")
	}
	if !strings.Contains(typedSoFar(f, a), "/clear") {
		t.Fatalf("expected /clear typed into agent, got:\n%s", typedSoFar(f, a))
	}

	// Undo the rewind by restoring the automatic backup checkpoint!
	undo, err := r.RestoreCheckpoint(ctx, v.ID, a.ID, res.Backup.ID, false)
	if err != nil {
		t.Fatalf("undo via backup: %v", err)
	}
	if !slices.Equal(undo.Restored, []string{"app.txt", "extra.txt"}) {
		t.Fatalf("undo restored = %v", undo.Restored)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "app.txt")); string(got) != "v2\n" {
		t.Fatalf("after undo app.txt = %q, want v2", got)
	}

	// End & delete session -> hidden checkpoint git refs must be cleaned up.
	if _, err := r.End(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	// Ensure session stays in history so Delete runs (write transcript or check refs).
	if err := r.Delete(ctx, v.ID); err != nil && !errors.Is(err, errs.NotFound) {
		t.Fatal(err)
	}
	if refs := run("for-each-ref", "refs/tofu/checkpoints"); refs != "" {
		t.Fatalf("checkpoint refs leaked after session delete:\n%s", refs)
	}
}
