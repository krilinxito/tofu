package board

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "core.autocrlf=false"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An orchestrator marked a task done before merging the worker's branch, and
// the check passed on a checkout without the code (ADR 0047).
func TestDoneNeedsTheWork(t *testing.T) {
	ctx, root := context.Background(), t.TempDir()
	gitIn(t, root, "init", "-q", "-b", "main")
	write(t, filepath.Join(root, "a.txt"), "a\n")
	gitIn(t, root, "add", "a.txt")
	gitIn(t, root, "commit", "-qm", "init")
	wt := filepath.Join(root, ".tofu", "worktrees", "w")
	gitIn(t, root, "worktree", "add", "-q", "-b", "tofu/w", wt)

	claim := func(id, dir string) {
		t.Helper()
		if _, err := Create(root, id, Card{Title: id}); err != nil {
			t.Fatal(err)
		}
		if c, err := Claim(root, id, "o", "s", "", Head(ctx, dir)); err != nil || c.Base == "" {
			t.Fatalf("%+v %v", c, err)
		}
	}
	done := func(id, dir string, o DoneOpts) (VerifyResult, error) {
		return CompleteTask(ctx, root, dir, id, "exit 0", 3, "", "", o)
	}
	refused := func(id, dir, want string, o DoneOpts) {
		t.Helper()
		if _, err := done(id, dir, o); !errors.Is(err, errs.Conflict) || !strings.Contains(err.Error(), want) {
			t.Fatalf("want a refusal with %q, got %v", want, err)
		}
		if c, _ := Get(root, id); c.Status != Doing || c.Attempts != 0 {
			t.Fatalf("a refusal is not an attempt: %+v", c)
		}
	}
	passes := func(id, dir string, o DoneOpts) {
		t.Helper()
		if res, err := done(id, dir, o); err != nil || !res.Passed || res.Card.Status != Done {
			t.Fatalf("%+v %v", res, err)
		}
	}
	factory := DoneOpts{MustCommit: true}

	claim("c1", root)
	write(t, filepath.Join(wt, "b.txt"), "b\n")
	refused("c1", root, "nothing changed", factory)
	refused("c1", wt, "commit your work on tofu/w", factory)
	gitIn(t, wt, "add", "b.txt")
	gitIn(t, wt, "commit", "-qm", "b")
	refused("c1", root, "tofu/w", factory) // names the branch to merge
	gitIn(t, root, "merge", "-q", "tofu/w")
	passes("c1", root, factory)

	claim("c2", root)
	passes("c2", root, DoneOpts{NoChanges: true})

	// In the user's own checkout nothing has to be committed, nor in a
	// worktree outside Factory.
	claim("c3", root)
	write(t, filepath.Join(root, "c.txt"), "c\n")
	passes("c3", root, factory)
	claim("c4", wt)
	write(t, filepath.Join(wt, "d.txt"), "d\n")
	passes("c4", wt, DoneOpts{})
}

func TestCardWithBOM(t *testing.T) {
	c := Parse("x", []byte("\ufeff---\r\ntitle: Add sum\r\nstatus: done\r\n---\r\nbody"))
	if c.Title != "Add sum" || c.Status != Done || c.Body != "body" {
		t.Fatalf("%+v", c)
	}
}
