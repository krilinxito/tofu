package files

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestChangeTrackerSnapshot(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(func() {
		// Git marks object files read-only on Windows, which blocks TempDir cleanup.
		_ = filepath.WalkDir(filepath.Join(root, ".git"), func(p string, _ os.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	os.WriteFile(filepath.Join(root, "keep.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(root, "remove.txt"), []byte("bye"), 0o644)
	os.MkdirAll(filepath.Join(root, "node_modules", "pkg"), 0o755)
	os.WriteFile(filepath.Join(root, "node_modules", "pkg", "index.js"), []byte("x"), 0o644)

	var tr ChangeTracker
	tr.EnsureBaseline("p1", root)

	// No changes yet.
	rep, err := tr.Changes(context.Background(), "p1", root)
	if err != nil || rep.Source != "snapshot" || len(rep.Changes) != 0 {
		t.Fatalf("initial: %+v err=%v", rep, err)
	}

	// Create folder + file, modify existing file, delete one, touch ignored folder.
	os.MkdirAll(filepath.Join(root, "sub", "empty"), 0o755)
	os.WriteFile(filepath.Join(root, "sub", "new.txt"), []byte("brand new"), 0o644)
	os.WriteFile(filepath.Join(root, "keep.txt"), []byte("hello world"), 0o644)
	os.Chtimes(filepath.Join(root, "keep.txt"), time.Now().Add(2*time.Second), time.Now().Add(2*time.Second))
	os.Remove(filepath.Join(root, "remove.txt"))
	os.WriteFile(filepath.Join(root, "node_modules", "pkg", "added.js"), []byte("ignored"), 0o644)

	rep, err = tr.Changes(context.Background(), "p1", root)
	if err != nil || rep.Source != "snapshot" {
		t.Fatalf("after changes: %+v err=%v", rep, err)
	}
	got := map[string]FileChange{}
	for _, c := range rep.Changes {
		got[c.Path] = c
	}
	if got["keep.txt"].Status != "modified" {
		t.Errorf("keep.txt = %+v", got["keep.txt"])
	}
	if got["remove.txt"].Status != "deleted" {
		t.Errorf("remove.txt = %+v", got["remove.txt"])
	}
	if got["sub"].Status != "added" || got["sub"].Kind != "dir" {
		t.Errorf("sub = %+v", got["sub"])
	}
	if got["sub/empty"].Status != "added" || got["sub/empty"].Kind != "dir" {
		t.Errorf("sub/empty = %+v", got["sub/empty"])
	}
	if got["sub/new.txt"].Status != "added" || got["sub/new.txt"].Kind != "file" {
		t.Errorf("sub/new.txt = %+v", got["sub/new.txt"])
	}
	if _, ok := got["node_modules/pkg/added.js"]; ok {
		t.Errorf("ignored dir leaked into changes: %+v", got)
	}

	// Resetting the baseline clears current changes.
	rep, err = tr.Reset(context.Background(), "p1", root)
	if err != nil || len(rep.Changes) != 0 {
		t.Fatalf("after reset: %+v err=%v", rep, err)
	}
}

func TestChangeTrackerGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	t.Cleanup(func() {
		// Git marks object files read-only on Windows, which blocks TempDir cleanup.
		_ = filepath.WalkDir(filepath.Join(root, ".git"), func(p string, _ os.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e", "MSYS_NO_PATHCONV=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("two\n"), 0o644)
	run("add", ".")
	run("commit", "-q", "-m", "init")

	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one changed\n"), 0o644)
	os.Remove(filepath.Join(root, "b.txt"))
	os.MkdirAll(filepath.Join(root, "dir"), 0o755)
	os.WriteFile(filepath.Join(root, "dir", "c.txt"), []byte("new\n"), 0o644)

	var tr ChangeTracker
	rep, err := tr.Changes(context.Background(), "g1", root)
	if err != nil || rep.Source != "git" {
		t.Fatalf("git report: %+v err=%v", rep, err)
	}
	got := map[string]string{}
	for _, c := range rep.Changes {
		got[c.Path] = c.Status
	}
	if got["a.txt"] != "modified" || got["b.txt"] != "deleted" || got["dir/c.txt"] != "added" {
		t.Fatalf("git changes = %+v", got)
	}
}
