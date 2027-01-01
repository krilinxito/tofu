package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func TestCheckpointCreatePreviewRestoreAndCleanup(t *testing.T) {
	ctx := context.Background()
	root, run := diffTestRepo(t)

	// Add a .gitignore with .env so we verify ignored secrets are never touched.
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".env\n*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(root, "add", ".gitignore")
	run(root, "commit", "-q", "-m", "gitignore")
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=keep-me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Pre-existing untracked file before turn 1.
	if err := os.WriteFile(filepath.Join(root, "draft.txt"), []byte("draft-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Capture checkpoint 1 before agent edits.
	cp1, err := CreateCheckpoint(ctx, root, root, "cp-turn-1")
	if err != nil {
		t.Fatalf("CreateCheckpoint: %v", err)
	}
	if cp1.Ref != CheckpointRefPrefix+"cp-turn-1" || cp1.TreeSHA == "" || cp1.CommitSHA == "" || cp1.HeadSHA == "" {
		t.Fatalf("unexpected snap: %+v", cp1)
	}

	// Hidden ref must not appear in branches or tags.
	if branches := run(root, "branch", "-a"); strings.Contains(branches, "cp-turn-1") {
		t.Fatalf("checkpoint leaked into branches: %s", branches)
	}
	if tags := run(root, "tag"); strings.Contains(tags, "cp-turn-1") {
		t.Fatalf("checkpoint leaked into tags: %s", tags)
	}

	// Simulate an agent turn: edit tracked file, modify untracked file, create a nested new file,
	// and stage another newly created file.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("line1\nbroken edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "draft.txt"), []byte("draft-v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "sub", "dir", "added.txt")
	if err := os.MkdirAll(filepath.Dir(nested), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nested, []byte("new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stagedNew := filepath.Join(root, "staged.txt")
	if err := os.WriteFile(stagedNew, []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(root, "add", "staged.txt")

	// Preview must report all 4 differences without changing disk.
	prev, err := PreviewCheckpoint(ctx, root, root, cp1.TreeSHA)
	if err != nil {
		t.Fatalf("PreviewCheckpoint: %v", err)
	}
	if len(prev.Files) != 4 {
		t.Fatalf("expected 4 changed files in preview, got %+v", prev.Files)
	}
	if !strings.Contains(prev.Diff, "-broken edit") || !strings.Contains(prev.Diff, "+line2") {
		t.Fatalf("preview diff missing expected lines:\n%s", prev.Diff)
	}

	// Restore checkpoint 1.
	res, err := RestoreCheckpoint(ctx, root, root, cp1.TreeSHA)
	if err != nil {
		t.Fatalf("RestoreCheckpoint: %v", err)
	}
	if !slices.Equal(res.Restored, []string{"a.txt", "draft.txt"}) {
		t.Fatalf("restored = %v, want [a.txt draft.txt]", res.Restored)
	}
	if !slices.Equal(res.Removed, []string{"staged.txt", "sub/dir/added.txt"}) {
		t.Fatalf("removed = %v, want [staged.txt sub/dir/added.txt]", res.Removed)
	}

	// Verify restored file contents, removed files + empty parent dirs, and untouched .env.
	gotA, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(gotA) != "line1\nline2\n" {
		t.Fatalf("a.txt = %q", gotA)
	}
	gotDraft, _ := os.ReadFile(filepath.Join(root, "draft.txt"))
	if string(gotDraft) != "draft-v1\n" {
		t.Fatalf("draft.txt = %q", gotDraft)
	}
	if _, err := os.Stat(nested); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected added.txt removed, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "sub")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected empty parent dir removed, err=%v", err)
	}
	gotEnv, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil || string(gotEnv) != "SECRET=keep-me\n" {
		t.Fatalf(".env must remain untouched: err=%v content=%q", err, gotEnv)
	}
	// Staged new file must no longer linger in git status.
	if st := run(root, "status", "--porcelain"); strings.Contains(st, "staged.txt") {
		t.Fatalf("staged.txt lingered in git status: %s", st)
	}

	// Restoring again is a no-op.
	again, err := RestoreCheckpoint(ctx, root, root, cp1.TreeSHA)
	if err != nil {
		t.Fatalf("second restore: %v", err)
	}
	if len(again.Restored) != 0 || len(again.Removed) != 0 {
		t.Fatalf("expected no-op restore, got %+v", again)
	}

	// Delete the ref cleanly.
	if err := DeleteCheckpointRef(ctx, root, root, cp1.Ref); err != nil {
		t.Fatalf("DeleteCheckpointRef: %v", err)
	}
	if out, err := gitRun(ctx, root, "rev-parse", "--verify", "--quiet", cp1.Ref); err == nil && out != "" {
		t.Fatalf("ref still exists after delete: %s", out)
	}
}

func TestCheckpointInWorktreeAndPathGuards(t *testing.T) {
	ctx := context.Background()
	root, _ := diffTestRepo(t)
	outside := t.TempDir()

	// Reject paths escaping projectRoot and bad ids/SHAs (AGENTS.md rule 5).
	if _, err := CreateCheckpoint(ctx, root, outside, "ok-id"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("outside dir: got %v, want BadRequest", err)
	}
	for _, badID := range []string{"", "../bad", "a/b", "-flag", "has space"} {
		if _, err := CreateCheckpoint(ctx, root, root, badID); !errors.Is(err, errs.BadRequest) {
			t.Errorf("bad id %q: got %v, want BadRequest", badID, err)
		}
	}
	for _, badSHA := range []string{"", "HEAD", "not-a-sha", "../../etc/passwd"} {
		if _, err := RestoreCheckpoint(ctx, root, root, badSHA); !errors.Is(err, errs.BadRequest) {
			t.Errorf("bad sha %q: got %v, want BadRequest", badSHA, err)
		}
	}
	if err := DeleteCheckpointRef(ctx, root, root, "refs/heads/main"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("delete branch ref: got %v, want BadRequest", err)
	}

	// Worktree checkpoint must isolate to worktree and leave main checkout untouched.
	wt, err := AddWorktree(ctx, root, "cp-wt")
	if err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	cp, err := CreateCheckpoint(ctx, root, wt.Path, "wt-1")
	if err != nil {
		t.Fatalf("CreateCheckpoint worktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "a.txt"), []byte("wt-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("main-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := RestoreCheckpoint(ctx, root, wt.Path, cp.TreeSHA)
	if err != nil {
		t.Fatalf("RestoreCheckpoint worktree: %v", err)
	}
	if !slices.Equal(res.Restored, []string{"a.txt"}) {
		t.Fatalf("wt restored = %v", res.Restored)
	}
	gotWT, _ := os.ReadFile(filepath.Join(wt.Path, "a.txt"))
	gotMain, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(gotWT) != "line1\nline2\n" {
		t.Fatalf("wt a.txt = %q", gotWT)
	}
	if string(gotMain) != "main-change\n" {
		t.Fatalf("main checkout was modified by worktree restore: %q", gotMain)
	}

	// Main checkout checkpoint MUST succeed when .tofu/worktrees/<wt> exists
	// (and is ignored in .git/info/exclude) and when .tofu/attachments exists.
	attDir := filepath.Join(root, ".tofu", "attachments")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "img.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainCP, err := CreateCheckpoint(ctx, root, root, "main-with-wt")
	if err != nil {
		t.Fatalf("CreateCheckpoint on main with existing worktree/attachments: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("main-change-2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainRes, err := RestoreCheckpoint(ctx, root, root, mainCP.TreeSHA)
	if err != nil {
		t.Fatalf("RestoreCheckpoint on main with existing worktree/attachments: %v", err)
	}
	if !slices.Equal(mainRes.Restored, []string{"a.txt"}) {
		t.Fatalf("main restored = %v", mainRes.Restored)
	}
	// Worktree and attachment must remain untouched.
	if _, err := os.Stat(filepath.Join(wt.Path, "a.txt")); err != nil {
		t.Fatalf("worktree disturbed by main restore: %v", err)
	}
	if _, err := os.Stat(filepath.Join(attDir, "img.png")); err != nil {
		t.Fatalf("attachment disturbed by main restore: %v", err)
	}
}
