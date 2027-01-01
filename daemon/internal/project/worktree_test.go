package project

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

func TestWorktreePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	for _, bad := range []string{"", "..", "../x", `..\x`, "a/b", `a\b`, "A", "-x", "x y", "x.", strings.Repeat("a", 41), "c:", "/x", `C:\x`} {
		if _, err := WorktreePath(root, bad); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	p, err := WorktreePath(root, "fix-login-2")
	if err != nil || p != filepath.Join(root, ".tofu", "worktrees", "fix-login-2") {
		t.Fatalf("%q %v", p, err)
	}
}

func gitRepo(t *testing.T, commit bool) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	root := filepath.Join(t.TempDir(), "proj")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(root, 0o755)
	run("init", "-q", "-b", "main")
	if commit {
		os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644)
		run("add", "a.txt")
		run("commit", "-q", "-m", "first")
	}
	return root
}

func TestWorktrees(t *testing.T) {
	ctx := context.Background()
	root := gitRepo(t, true)
	w, err := AddWorktree(ctx, root, "fix-login")
	if err != nil {
		t.Fatal(err)
	}
	if w.Branch != "tofu/fix-login" || w.Path != filepath.Join(root, ".tofu", "worktrees", "fix-login") {
		t.Fatalf("%+v", w)
	}
	if _, err := os.Stat(filepath.Join(w.Path, "a.txt")); err != nil {
		t.Fatal("the worktree has no files:", err)
	}
	// Again: the same one.
	if w2, err := AddWorktree(ctx, root, "fix-login"); err != nil || w2.Path != w.Path {
		t.Fatalf("again: %+v %v", w2, err)
	}
	// Out of the project's git status, through the local exclude file only.
	out, _ := exec.Command("git", "-C", root, "status", "--porcelain").Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("status shows: %s", out)
	}
	ex, _ := os.ReadFile(filepath.Join(root, ".git", "info", "exclude"))
	if strings.Count(string(ex), "/.tofu/worktrees/") != 1 {
		t.Fatalf("exclude: %s", ex)
	}
	list, err := ListWorktrees(ctx, root)
	if err != nil || len(list) != 1 || list[0].Name != "fix-login" || list[0].Branch != "tofu/fix-login" {
		t.Fatalf("list: %+v %v", list, err)
	}

	// Changes nobody committed stop a removal, unless forced.
	os.WriteFile(filepath.Join(w.Path, "new.txt"), []byte("x"), 0o644)
	if err := RemoveWorktree(ctx, root, "fix-login", false); !errors.Is(err, errs.Conflict) {
		t.Fatalf("dirty remove: %v", err)
	}
	if err := RemoveWorktree(ctx, root, "fix-login", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Fatal("worktree folder left")
	}
	if err := RemoveWorktree(ctx, root, "fix-login", false); !errors.Is(err, errs.NotFound) {
		t.Fatalf("remove twice: %v", err)
	}
	if err := RemoveWorktree(ctx, root, "../x", false); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("bad name: %v", err)
	}
	// The branch stays, and a worktree of the same name picks it up again.
	if w, err := AddWorktree(ctx, root, "fix-login"); err != nil || w.Branch != "tofu/fix-login" {
		t.Fatalf("again after remove: %+v %v", w, err)
	}
}

func TestWorktreeRefusals(t *testing.T) {
	ctx := context.Background()
	// Without a commit, new versions of git start an empty branch; older ones refuse.
	if _, err := AddWorktree(ctx, gitRepo(t, false), "x"); err != nil && !errors.Is(err, errs.Conflict) {
		t.Fatalf("no commit: %v", err)
	}
	plain := t.TempDir()
	if _, err := AddWorktree(ctx, plain, "x"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("not a repository: %v", err)
	}
	// A project in a subfolder of a repository can't have them.
	root := gitRepo(t, true)
	sub := filepath.Join(root, "sub")
	os.MkdirAll(sub, 0o755)
	if _, err := AddWorktree(ctx, sub, "x"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("subfolder: %v", err)
	}
}

func TestWorktreeSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Add PDF viewer":           "add-pdf-viewer",
		"  ¿Arreglar  login?":      "arreglar-login",
		"ñandú":                    "and",
		"!!!":                      "",
		strings.Repeat("abc ", 20): "abc-abc-abc-abc-abc-abc-abc-abc-abc-abc",
	} {
		got := WorktreeSlug(in)
		if got != want || (got != "" && !worktreeName.MatchString(got)) {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestIsTransientWorktreeLock(t *testing.T) {
	for _, s := range []string{
		"error: failed to delete 'C:/proj/.tofu/worktrees/wt1': Permission denied",
		"Access is denied.",
		"Directory not empty",
		"The process cannot access the file because it is being used by another process.",
	} {
		if !isTransientWorktreeLock(s) {
			t.Errorf("expected transient lock for %q", s)
		}
	}
	if isTransientWorktreeLock("fatal: contains modified or untracked files") {
		t.Error("dirty worktree must not be treated as transient lock")
	}
}
