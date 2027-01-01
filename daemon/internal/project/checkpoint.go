package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/gitenv"
)

// CheckpointRefPrefix namespaces hidden git refs for per-turn workspace
// checkpoints so they never show up in branches, tags, or pushes (ADR 0055).
const CheckpointRefPrefix = "refs/tofu/checkpoints/"

var (
	checkpointIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	gitSHARe       = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
)

// CheckpointSnap is the git commit/tree captured for a workspace checkpoint.
type CheckpointSnap struct {
	Ref       string `json:"ref"`
	CommitSHA string `json:"commit_sha"`
	TreeSHA   string `json:"tree_sha"`
	HeadSHA   string `json:"head_sha"`
}

// CheckpointPreview shows what restoring a checkpoint would change right now.
type CheckpointPreview struct {
	Diff      string     `json:"diff"`
	Truncated bool       `json:"truncated"`
	Files     []DiffFile `json:"files"`
}

// CheckpointRestore lists the files modified/recreated and removed on disk
// when restoring a checkpoint.
type CheckpointRestore struct {
	Restored []string `json:"restored"`
	Removed  []string `json:"removed"`
}

// CreateCheckpoint captures the full working tree state of dir (tracked,
// staged, and non-ignored untracked files) into a hidden git ref without
// modifying the repository's real index, HEAD, or stash.
func CreateCheckpoint(ctx context.Context, projectRoot, dir, id string) (CheckpointSnap, error) {
	var snap CheckpointSnap
	if !checkpointIDRe.MatchString(id) {
		return snap, fmt.Errorf("%w: invalid checkpoint id", errs.BadRequest)
	}
	target, err := resolveCheckpointDir(ctx, projectRoot, dir)
	if err != nil {
		return snap, err
	}
	treeSHA, err := snapshotTree(ctx, target)
	if err != nil {
		return snap, err
	}
	headSHA, _ := gitRun(ctx, target, "rev-parse", "--verify", "--quiet", "HEAD")
	headSHA = strings.TrimSpace(headSHA)

	args := []string{"commit-tree", treeSHA, "-m", "tofu checkpoint " + id}
	if headSHA != "" {
		args = []string{"commit-tree", treeSHA, "-p", headSHA, "-m", "tofu checkpoint " + id}
	}
	commitSHA, err := gitWithEnv(ctx, target, checkpointAuthorEnv(), args...)
	if err != nil {
		return snap, fmt.Errorf("create checkpoint commit: %w", err)
	}
	commitSHA = strings.TrimSpace(commitSHA)
	ref := CheckpointRefPrefix + id
	if _, err := gitRun(ctx, target, "update-ref", ref, commitSHA); err != nil {
		return snap, fmt.Errorf("pin checkpoint ref: %w", err)
	}
	return CheckpointSnap{
		Ref:       ref,
		CommitSHA: commitSHA,
		TreeSHA:   treeSHA,
		HeadSHA:   headSHA,
	}, nil
}

// PreviewCheckpoint computes the diff from the current working tree to the
// saved checkpoint tree, showing exactly what restoring it would change.
func PreviewCheckpoint(ctx context.Context, projectRoot, dir, treeSHA string) (CheckpointPreview, error) {
	res := CheckpointPreview{Files: []DiffFile{}}
	if !gitSHARe.MatchString(treeSHA) {
		return res, fmt.Errorf("%w: invalid checkpoint tree", errs.BadRequest)
	}
	target, err := resolveCheckpointDir(ctx, projectRoot, dir)
	if err != nil {
		return res, err
	}
	if _, err := gitRun(ctx, target, "cat-file", "-e", treeSHA+"^{tree}"); err != nil {
		return res, fmt.Errorf("%w: checkpoint snapshot is no longer in git", errs.NotFound)
	}
	nowTree, err := snapshotTree(ctx, target)
	if err != nil {
		return res, err
	}
	if nowTree == treeSHA {
		return res, nil
	}

	var diffBuf limitedBuffer
	diffBuf.limit = maxDiffBytes
	if err := runGitDiff(ctx, target, &diffBuf, "diff", "--no-ext-diff", nowTree, treeSHA); err != nil {
		return res, err
	}
	fileMap := map[string]*DiffFile{}
	if out, err := runGitBytes(ctx, target, "diff", "--name-status", "--no-renames", "-z", nowTree, treeSHA); err == nil {
		parseNameStatusZ(out, fileMap)
	}
	if out, err := runGitBytes(ctx, target, "diff", "--numstat", "--no-renames", "-z", nowTree, treeSHA); err == nil {
		parseNumstatZ(out, fileMap)
	}

	res.Diff = diffBuf.String()
	res.Truncated = diffBuf.truncated
	res.Files = make([]DiffFile, 0, len(fileMap))
	for _, f := range fileMap {
		res.Files = append(res.Files, *f)
	}
	sort.Slice(res.Files, func(i, j int) bool {
		return res.Files[i].Path < res.Files[j].Path
	})
	return res, nil
}

// RestoreCheckpoint surgically restores dir's working tree to match treeSHA.
// Only files that differ from treeSHA are written or removed; ignored files
// (.env, node_modules, .tofu/worktrees, etc.) and git commit history are untouched.
func RestoreCheckpoint(ctx context.Context, projectRoot, dir, treeSHA string) (CheckpointRestore, error) {
	res := CheckpointRestore{Restored: []string{}, Removed: []string{}}
	if !gitSHARe.MatchString(treeSHA) {
		return res, fmt.Errorf("%w: invalid checkpoint tree", errs.BadRequest)
	}
	target, err := resolveCheckpointDir(ctx, projectRoot, dir)
	if err != nil {
		return res, err
	}
	if _, err := gitRun(ctx, target, "cat-file", "-e", treeSHA+"^{tree}"); err != nil {
		return res, fmt.Errorf("%w: checkpoint snapshot is no longer in git", errs.NotFound)
	}
	nowTree, err := snapshotTree(ctx, target)
	if err != nil {
		return res, err
	}
	if nowTree == treeSHA {
		return res, nil
	}

	raw, err := runGitBytes(ctx, target, "diff-tree", "-r", "--no-renames", "--name-status", "-z", nowTree, treeSHA)
	if err != nil {
		return res, fmt.Errorf("compare checkpoint tree: %w", err)
	}
	var toRestore, toRemove []string
	parts := bytes.Split(raw, []byte{0})
	for i := 0; i+1 < len(parts); i += 2 {
		code := string(parts[i])
		rel := string(parts[i+1])
		if code == "" || rel == "" {
			continue
		}
		cleanRel, err := validateCheckpointPath(target, rel)
		if err != nil {
			continue
		}
		if code[0] == 'D' {
			toRemove = append(toRemove, cleanRel)
		} else {
			toRestore = append(toRestore, cleanRel)
		}
	}

	// Remove files created after the checkpoint (never following symlinks outside target).
	for _, rel := range toRemove {
		abs := filepath.Join(target, filepath.FromSlash(rel))
		if !withinDir(target, abs) {
			continue
		}
		if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
			return res, fmt.Errorf("remove %s: %w", rel, err)
		}
		pruneEmptyParents(target, filepath.Dir(abs))
		res.Removed = append(res.Removed, rel)
	}
	if len(res.Removed) > 0 {
		// Unstage any newly added files we just deleted so git status stays clean.
		args := append([]string{"rm", "--cached", "-q", "--ignore-unmatch", "--"}, res.Removed...)
		_, _ = gitRun(ctx, target, args...)
	}

	// Checkout only differing files from treeSHA using an isolated temp index.
	if len(toRestore) > 0 {
		tmpIndex, cleanup, err := tempIndexPath()
		if err != nil {
			return res, err
		}
		defer cleanup()

		idxEnv := []string{"GIT_INDEX_FILE=" + tmpIndex}
		if _, err := gitWithEnv(ctx, target, idxEnv, "read-tree", treeSHA); err != nil {
			return res, fmt.Errorf("read checkpoint tree: %w", err)
		}
		var stdin bytes.Buffer
		for _, rel := range toRestore {
			stdin.WriteString(rel)
			stdin.WriteByte(0)
		}
		if err := gitWithEnvStdin(ctx, target, idxEnv, &stdin, "checkout-index", "-f", "-z", "--stdin"); err != nil {
			return res, fmt.Errorf("restore checkpoint files: %w", err)
		}
		res.Restored = append(res.Restored, toRestore...)
	}

	sort.Strings(res.Restored)
	sort.Strings(res.Removed)
	return res, nil
}

// DeleteCheckpointRef deletes a hidden refs/tofu/checkpoints/<id> reference.
func DeleteCheckpointRef(ctx context.Context, projectRoot, dir, ref string) error {
	if !strings.HasPrefix(ref, CheckpointRefPrefix) {
		return fmt.Errorf("%w: invalid checkpoint ref", errs.BadRequest)
	}
	id := strings.TrimPrefix(ref, CheckpointRefPrefix)
	if !checkpointIDRe.MatchString(id) {
		return fmt.Errorf("%w: invalid checkpoint ref", errs.BadRequest)
	}
	target, err := resolveCheckpointDir(ctx, projectRoot, dir)
	if err != nil {
		return err
	}
	_, err = gitRun(ctx, target, "update-ref", "-d", ref)
	return err
}

// resolveCheckpointDir verifies that dir is inside projectRoot (never escaping
// via symlinks or junctions, AGENTS.md rule 5) and is inside a git work tree.
func resolveCheckpointDir(ctx context.Context, projectRoot, dir string) (string, error) {
	root, err := NormalizeRoot(projectRoot)
	if err != nil {
		return "", err
	}
	target := root
	if strings.TrimSpace(dir) != "" {
		target, err = NormalizeRoot(dir)
		if err != nil {
			return "", err
		}
	}
	if !withinDir(root, target) {
		return "", fmt.Errorf("%w: checkpoint directory escapes project root", errs.BadRequest)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", err
	}
	if !withinDir(realRoot, realTarget) {
		return "", fmt.Errorf("%w: checkpoint directory escapes project root", errs.BadRequest)
	}
	out, err := gitRun(ctx, target, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(out) != "true" {
		return "", fmt.Errorf("%w: not a git repository", errs.Conflict)
	}
	return target, nil
}

// snapshotTree writes the current working tree (tracked + staged + non-ignored
// untracked files, excluding Tofu's internal worktrees/attachments) to a git
// tree object using a throwaway GIT_INDEX_FILE so the real index is untouched.
func snapshotTree(ctx context.Context, dir string) (string, error) {
	tmpIndex, cleanup, err := tempIndexPath()
	if err != nil {
		return "", err
	}
	defer cleanup()

	idxEnv := []string{"GIT_INDEX_FILE=" + tmpIndex}
	if _, err := gitWithEnv(ctx, dir, idxEnv, "add", "-A", "--", "."); err != nil {
		return "", fmt.Errorf("stage checkpoint tree: %w", err)
	}
	// Strip Tofu's internal folders from the throwaway index in case they are
	// not yet listed in .git/info/exclude (never pass :(exclude) to git add,
	// which exits 1 when the excluded path already exists and is gitignored).
	_, _ = gitWithEnv(ctx, dir, idxEnv, "rm", "-r", "--cached", "-q", "--ignore-unmatch", "--", ".tofu/worktrees", ".tofu/attachments")
	treeSHA, err := gitWithEnv(ctx, dir, idxEnv, "write-tree")
	if err != nil {
		return "", fmt.Errorf("write checkpoint tree: %w", err)
	}
	return strings.TrimSpace(treeSHA), nil
}

func validateCheckpointPath(target, rel string) (string, error) {
	cleanRel, err := validateDiffRelPath(target, rel)
	if err != nil {
		return "", err
	}
	if cleanRel == ".git" || strings.HasPrefix(cleanRel, ".git/") || isTofuSkippedRel(cleanRel) {
		return "", fmt.Errorf("%w: protected path", errs.BadRequest)
	}
	return cleanRel, nil
}

func tempIndexPath() (string, func(), error) {
	dir, err := os.MkdirTemp("", "tofu-cp-*")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, "index"), func() { _ = os.RemoveAll(dir) }, nil
}

func pruneEmptyParents(root, dir string) {
	root = filepath.Clean(root)
	cur := filepath.Clean(dir)
	for cur != root && withinDir(root, cur) {
		if err := os.Remove(cur); err != nil {
			break // non-empty or permission error
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
}

func checkpointAuthorEnv() []string {
	return []string{
		"GIT_AUTHOR_NAME=Tofu",
		"GIT_AUTHOR_EMAIL=tofu@localhost",
		"GIT_COMMITTER_NAME=Tofu",
		"GIT_COMMITTER_EMAIL=tofu@localhost",
	}
}

func gitWithEnv(ctx context.Context, dir string, extraEnv []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(gitenv.Env(), extraEnv...)
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("%w: git isn't installed", errs.Conflict)
		}
		return s, fmt.Errorf("git %s: %s", args[0], s)
	}
	return s, nil
}

func gitWithEnvStdin(ctx context.Context, dir string, extraEnv []string, stdin *bytes.Buffer, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(gitenv.Env(), extraEnv...)
	cmd.Stdin = stdin
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%w: git isn't installed", errs.Conflict)
		}
		return fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(out)))
	}
	return nil
}
