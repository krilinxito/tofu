package gitenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Looking at a repository must not touch its index.
func TestEnvLeavesTheIndexAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	dir := t.TempDir()
	git := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(nil, "init", "-q")
	git(nil, "add", "-A")
	git(nil, "commit", "-qm", "init")
	// Same content, other time: a plain status would refresh the index.
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, past, past); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	git(Env(), "status", "--porcelain")
	if after, _ := os.ReadFile(index); string(after) != string(before) {
		t.Fatal("git status rewrote the index")
	}
	git(nil, "status", "--porcelain")
	if after, _ := os.ReadFile(index); string(after) == string(before) {
		t.Skip("this git doesn't refresh the index on status")
	}
}
