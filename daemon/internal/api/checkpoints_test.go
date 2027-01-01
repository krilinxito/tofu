package api

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestCheckpointsAPI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	e := newEnv(t)
	repo := filepath.Join(e.dir, "gitrepo")
	t.Cleanup(func() {
		_ = filepath.WalkDir(repo, func(p string, _ os.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_NOSYSTEM=1", "MSYS_NO_PATHCONV=1",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	runGit("init", "-q", "-b", "main")
	runGit("config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "f.txt")
	runGit("commit", "-q", "-m", "init")

	var proj store.Project
	if code := e.do(t, "POST", "/projects", map[string]any{"root": repo, "slug": "gitrepo"}, &proj); code != http.StatusCreated {
		t.Fatalf("add project: %d", code)
	}
	var created struct {
		Session session.View `json:"session"`
	}
	if code := e.do(t, "POST", "/sessions", map[string]any{"project": proj.ID, "agent": "claude"}, &created); code != http.StatusCreated {
		t.Fatalf("create session: %d", code)
	}
	sid := created.Session.ID
	aid := created.Session.Agents[0].ID

	// Bring agent to idle via Registered event so restore is allowed.
	if err := e.reg.Observe(context.Background(), aid, "claude", time.Now(), agent.Batch{
		Conversation: "conv-api-1",
		Switch:       true,
		Events:       []agent.Event{{Type: agent.Registered}},
	}); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated request must be rejected (AGENTS.md rule 4).
	resp, err := http.Get(e.srv.URL + "/api/v1/sessions/" + sid + "/agents/" + aid + "/checkpoints")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp.StatusCode)
	}

	// Manual checkpoint create.
	var cp store.Checkpoint
	if code := e.do(t, "POST", "/sessions/"+sid+"/agents/"+aid+"/checkpoints", map[string]any{"label": "Before refactor"}, &cp); code != http.StatusCreated {
		t.Fatalf("create checkpoint: %d", code)
	}
	if cp.ID == "" || cp.Kind != session.CheckpointManual || cp.Prompt != "Before refactor" {
		t.Fatalf("unexpected checkpoint: %+v", cp)
	}

	// Edit file on disk, then preview & restore via API.
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var prev project.CheckpointPreview
	if code := e.do(t, "GET", "/sessions/"+sid+"/agents/"+aid+"/checkpoints/"+cp.ID+"/diff", nil, &prev); code != http.StatusOK {
		t.Fatalf("preview checkpoint: %d", code)
	}
	if len(prev.Files) != 1 || prev.Files[0].Path != "f.txt" {
		t.Fatalf("preview files = %+v", prev.Files)
	}

	var restored session.RestoreResult
	if code := e.do(t, "POST", "/sessions/"+sid+"/agents/"+aid+"/checkpoints/"+cp.ID+"/restore", map[string]any{"clear": false}, &restored); code != http.StatusOK {
		t.Fatalf("restore checkpoint: %d", code)
	}
	if restored.Backup == nil || len(restored.Restored) != 1 || restored.Restored[0] != "f.txt" {
		t.Fatalf("unexpected restore result: %+v", restored)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "f.txt")); string(got) != "hello\n" {
		t.Fatalf("f.txt = %q, want hello", got)
	}

	var list struct {
		Checkpoints []store.Checkpoint `json:"checkpoints"`
	}
	if code := e.do(t, "GET", "/sessions/"+sid+"/agents/"+aid+"/checkpoints", nil, &list); code != http.StatusOK {
		t.Fatalf("list checkpoints: %d", code)
	}
	if len(list.Checkpoints) != 2 {
		t.Fatalf("expected 2 checkpoints (manual + backup), got %d", len(list.Checkpoints))
	}
}
