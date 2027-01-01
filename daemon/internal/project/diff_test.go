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

func diffTestRepo(t *testing.T) (string, func(dir string, args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	root := filepath.Join(t.TempDir(), "repo")
	cleanupWritableDir(t, root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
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
	run(root, "init", "-q", "-b", "main")
	run(root, "config", "user.name", "Test User")
	run(root, "config", "user.email", "test@example.com")
	run(root, "config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(root, "add", "a.txt")
	run(root, "commit", "-q", "-m", "initial")
	return root, run
}

func TestDiffMainAndWorktree(t *testing.T) {
	ctx := context.Background()
	root, run := diffTestRepo(t)

	// Modify tracked file and add an untracked file in main checkout.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("line1\nline2-mod\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Diff(ctx, root, "", "")
	if err != nil {
		t.Fatalf("Diff main: %v", err)
	}
	if res.Branch != "main" || res.Base != "HEAD" || res.Truncated {
		t.Fatalf("unexpected diff meta: %+v", res)
	}
	if !strings.Contains(res.Diff, "+line2-mod") {
		t.Fatalf("diff missing modified line: %s", res.Diff)
	}
	if len(res.Files) != 2 {
		t.Fatalf("expected 2 files, got %+v", res.Files)
	}
	if res.Files[0].Path != "a.txt" || res.Files[0].Status != "modified" || res.Files[0].Added != 2 || res.Files[0].Deleted != 1 {
		t.Errorf("files[0] = %+v", res.Files[0])
	}
	if res.Files[1].Path != "notes.txt" || res.Files[1].Status != "untracked" || res.Files[1].Added != 2 {
		t.Errorf("files[1] = %+v", res.Files[1])
	}

	// Single-file filter.
	onlyA, err := Diff(ctx, root, "", "a.txt")
	if err != nil {
		t.Fatalf("Diff single file: %v", err)
	}
	if len(onlyA.Files) != 1 || onlyA.Files[0].Path != "a.txt" {
		t.Fatalf("single file filter failed: %+v", onlyA.Files)
	}

	// Clean main checkout, create a worktree, commit + edit in worktree.
	run(root, "checkout", "--", "a.txt")
	_ = os.Remove(filepath.Join(root, "notes.txt"))

	wt, err := AddWorktree(ctx, root, "feat-1")
	if err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "feature.txt"), []byte("feat line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wt.Path, "add", "feature.txt")
	run(wt.Path, "commit", "-q", "-m", "add feature")
	if err := os.WriteFile(filepath.Join(wt.Path, "a.txt"), []byte("line1\nline2\nwt-working\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	wtDiff, err := Diff(ctx, root, "feat-1", "")
	if err != nil {
		t.Fatalf("Diff worktree: %v", err)
	}
	if wtDiff.Branch != "tofu/feat-1" || wtDiff.Base != "main" {
		t.Fatalf("worktree diff meta: %+v", wtDiff)
	}
	if !strings.Contains(wtDiff.Diff, "+feat line") || !strings.Contains(wtDiff.Diff, "+wt-working") {
		t.Fatalf("worktree diff missing committed or working change: %s", wtDiff.Diff)
	}
	if len(wtDiff.Files) != 2 {
		t.Fatalf("expected 2 files in worktree diff, got %+v", wtDiff.Files)
	}
}

func TestDiffValidationAndTruncation(t *testing.T) {
	ctx := context.Background()
	root, _ := diffTestRepo(t)

	// Path traversal and option injection checks.
	for _, badRel := range []string{"../escape", "a/../../b", "-p", "--output=/tmp/x", "/abs/file", `C:\evil`, "./-flag"} {
		if _, err := Diff(ctx, root, "", badRel); !errors.Is(err, errs.BadRequest) {
			t.Errorf("Diff relPath %q: got %v, want BadRequest", badRel, err)
		}
	}
	for _, badWT := range []string{"../evil", "a/b", "-flag", "UPPER"} {
		if _, err := Diff(ctx, root, badWT, ""); !errors.Is(err, errs.BadRequest) {
			t.Errorf("Diff worktree %q: got %v, want BadRequest", badWT, err)
		}
	}
	if _, err := Diff(ctx, root, "nonexistent-wt", ""); !errors.Is(err, errs.NotFound) {
		t.Errorf("missing worktree: got %v, want NotFound", err)
	}

	// Truncation at 512 KB.
	big := strings.Repeat("0123456789abcdef0123456789abcdef\n", 20000) // ~660 KB
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Diff(ctx, root, "", "a.txt")
	if err != nil {
		t.Fatalf("Diff big: %v", err)
	}
	if !res.Truncated {
		t.Fatalf("expected Truncated=true for >512KB diff (len=%d)", len(res.Diff))
	}
	if len(res.Diff) > maxDiffBytes {
		t.Fatalf("Diff length %d exceeds cap %d", len(res.Diff), maxDiffBytes)
	}
}

func TestMergeWorktreeSuccessAndRemove(t *testing.T) {
	ctx := context.Background()
	root, run := diffTestRepo(t)

	wt, err := AddWorktree(ctx, root, "add-file")
	if err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "new.txt"), []byte("hello from worktree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wt.Path, "add", "new.txt")
	run(wt.Path, "commit", "-q", "-m", "add new.txt")

	// Dirty main checkout must block merge.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := MergeWorktree(ctx, root, "add-file", false); !errors.Is(err, errs.Conflict) {
		t.Fatalf("dirty main merge: got %v, want Conflict", err)
	}
	run(root, "checkout", "--", "a.txt")

	// Merge and remove worktree.
	mr, err := MergeWorktree(ctx, root, "add-file", true)
	if err != nil {
		t.Fatalf("MergeWorktree: %v", err)
	}
	if mr.Branch != "tofu/add-file" || mr.Into != "main" {
		t.Fatalf("unexpected MergeResult: %+v", mr)
	}
	got, err := os.ReadFile(filepath.Join(root, "new.txt"))
	if err != nil || string(got) != "hello from worktree\n" {
		t.Fatalf("merged file missing or wrong: %q %v", got, err)
	}
	if _, err := os.Stat(wt.Path); !os.IsNotExist(err) {
		t.Fatalf("worktree should have been removed after merge")
	}
}

func TestMergeWorktreeConflictAbortsCleanly(t *testing.T) {
	ctx := context.Background()
	root, run := diffTestRepo(t)

	wt, err := AddWorktree(ctx, root, "conflict-wt")
	if err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}

	// Conflicting edit on worktree branch.
	if err := os.WriteFile(filepath.Join(wt.Path, "a.txt"), []byte("worktree change\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wt.Path, "add", "a.txt")
	run(wt.Path, "commit", "-q", "-m", "wt edit")

	// Conflicting edit on main branch.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("main change\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(root, "add", "a.txt")
	run(root, "commit", "-q", "-m", "main edit")

	_, err = MergeWorktree(ctx, root, "conflict-wt", true)
	if !errors.Is(err, errs.Conflict) {
		t.Fatalf("expected Conflict on merge conflict, got %v", err)
	}

	// Verify merge was aborted cleanly (no MERGE_HEAD, clean working tree).
	status := run(root, "status", "--porcelain")
	if status != "" {
		t.Fatalf("main checkout left dirty after aborted merge: %q", status)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".git", "MERGE_HEAD")); !os.IsNotExist(statErr) {
		t.Fatalf("MERGE_HEAD still present after conflict abort")
	}
	// Worktree must still exist because merge failed.
	if _, statErr := os.Stat(wt.Path); statErr != nil {
		t.Fatalf("worktree should remain after failed merge: %v", statErr)
	}
}

func TestCleanMainAllowsTofuBoardEditsAndRefusesCodeEdits(t *testing.T) {
	ctx := context.Background()
	root, run := diffTestRepo(t)

	// Commit a tracked .tofu/cards/t1.md (matching MANUAL §11).
	card := filepath.Join(root, ".tofu", "cards", "t1.md")
	if err := os.MkdirAll(filepath.Dir(card), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(card, []byte("---\nid: t1\nstatus: todo\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(root, "add", ".tofu/cards/t1.md")
	run(root, "commit", "-q", "-m", "add board card")

	// Create a worktree with a clean committed code change.
	wt, err := AddWorktree(ctx, root, "wt-factory")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "feat.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wt.Path, "add", "feat.txt")
	run(wt.Path, "commit", "-q", "-m", "add feat")

	// Simulate Factory task_claim updating tracked .tofu/cards/t1.md in main.
	if err := os.WriteFile(card, []byte("---\nid: t1\nstatus: doing\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CleanMain(ctx, root); err != nil {
		t.Fatalf("CleanMain refused tracked .tofu/cards edit: %v", err)
	}
	if _, err := MergeWorktree(ctx, root, "wt-factory", true); err != nil {
		t.Fatalf("MergeWorktree blocked by .tofu/cards edit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "feat.txt")); err != nil {
		t.Fatalf("feat.txt not merged: %v", err)
	}

	// Non-.tofu tracked edit must still be refused.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("dirty code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CleanMain(ctx, root); !errors.Is(err, errs.Conflict) {
		t.Fatalf("CleanMain allowed dirty code edit: got %v, want Conflict", err)
	}
}
