package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/gitenv"
)

const maxDiffBytes = 512 << 10 // 512 KB

// DiffFile summarizes changes to a single file in a git diff.
type DiffFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

// DiffResult holds the unified diff and per-file summary for a project or worktree.
type DiffResult struct {
	Branch    string     `json:"branch"`
	Base      string     `json:"base"`
	Diff      string     `json:"diff"`
	Truncated bool       `json:"truncated"`
	Files     []DiffFile `json:"files"`
}

// MergeResult describes a completed merge of a worktree branch into the main checkout.
type MergeResult struct {
	Branch  string `json:"branch"`
	Into    string `json:"into"`
	Summary string `json:"summary"`
}

// Diff returns the git diff and file summary for a project checkout or a named
// Tofu worktree. When relPath is non-empty, the diff is restricted to that path.
// Diff output is capped at 512 KB (setting Truncated = true when exceeded).
func Diff(ctx context.Context, root, worktree, relPath string) (DiffResult, error) {
	var res DiffResult
	res.Files = []DiffFile{}

	root, err := NormalizeRoot(root)
	if err != nil {
		return res, err
	}

	targetDir := root
	if worktree != "" {
		wtPath, err := WorktreePath(root, worktree)
		if err != nil {
			return res, err
		}
		st, err := os.Stat(wtPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return res, fmt.Errorf("%w: worktree %s", errs.NotFound, worktree)
			}
			return res, err
		}
		if !st.IsDir() {
			return res, fmt.Errorf("%w: worktree %s is not a folder", errs.Conflict, worktree)
		}
		targetDir = wtPath
	}

	var cleanRel string
	if relPath != "" {
		cleanRel, err = validateDiffRelPath(targetDir, relPath)
		if err != nil {
			return res, err
		}
	}

	if out, err := gitRun(ctx, targetDir, "rev-parse", "--is-inside-work-tree"); err != nil || out != "true" {
		return res, fmt.Errorf("%w: not a git repository", errs.Conflict)
	}

	res.Branch = currentBranch(ctx, targetDir)

	var pathArgs []string
	if cleanRel != "" {
		pathArgs = []string{"--", cleanRel}
	}

	fileMap := map[string]*DiffFile{}
	var diffBuf limitedBuffer
	diffBuf.limit = maxDiffBytes

	if worktree != "" {
		base := currentBranch(ctx, root)
		if base == "" {
			base = "HEAD"
		}
		res.Base = base

		if mb, err := gitRun(ctx, targetDir, "merge-base", base, "HEAD"); err == nil && mb != "" {
			// Diffing merge-base against the working tree includes both
			// committed branch changes (base...HEAD) and uncommitted worktree edits.
			if err := runGitDiff(ctx, targetDir, &diffBuf, append([]string{"diff", mb}, pathArgs...)...); err != nil {
				return res, err
			}
			collectDiffSummary(ctx, targetDir, fileMap, mb, pathArgs)
		} else {
			if err := runGitDiff(ctx, targetDir, &diffBuf, append([]string{"diff", base + "...HEAD"}, pathArgs...)...); err != nil {
				return res, err
			}
			collectDiffSummary(ctx, targetDir, fileMap, base+"...HEAD", pathArgs)
			if err := runGitDiff(ctx, targetDir, &diffBuf, append([]string{"diff", "HEAD"}, pathArgs...)...); err != nil {
				return res, err
			}
			collectDiffSummary(ctx, targetDir, fileMap, "HEAD", pathArgs)
		}
	} else {
		res.Base = "HEAD"
		if _, err := gitRun(ctx, targetDir, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
			if err := runGitDiff(ctx, targetDir, &diffBuf, append([]string{"diff", "HEAD"}, pathArgs...)...); err != nil {
				return res, err
			}
			collectDiffSummary(ctx, targetDir, fileMap, "HEAD", pathArgs)
		} else {
			// Repository has no commits yet: show staged + unstaged changes.
			if err := runGitDiff(ctx, targetDir, &diffBuf, append([]string{"diff", "--cached"}, pathArgs...)...); err != nil {
				return res, err
			}
			collectDiffSummary(ctx, targetDir, fileMap, "--cached", pathArgs)
			if err := runGitDiff(ctx, targetDir, &diffBuf, append([]string{"diff"}, pathArgs...)...); err != nil {
				return res, err
			}
			collectDiffSummary(ctx, targetDir, fileMap, "", pathArgs)
		}
	}

	collectUntrackedFiles(ctx, targetDir, fileMap, pathArgs)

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

// CleanMain refuses a main checkout with uncommitted changes to tracked files
// outside Tofu's own .tofu/ metadata folder (board cards, specs, roadmap), so
// Factory's `task_claim` editing tracked .tofu/cards/ does not block merges.
func CleanMain(ctx context.Context, root string) error {
	raw, err := runGitBytes(ctx, root, "status", "--porcelain=v1", "--untracked-files=no", "-z")
	if err != nil {
		return fmt.Errorf("%w: %v", errs.Conflict, err)
	}
	parts := bytes.Split(raw, []byte{0})
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) < 4 {
			continue
		}
		x, y := rec[0], rec[1]
		p := filepath.ToSlash(string(rec[3:]))
		if x == 'R' || y == 'R' || x == 'C' || y == 'C' {
			i++
		}
		if p == ".tofu" || strings.HasPrefix(p, ".tofu/") {
			continue
		}
		return fmt.Errorf("%w: main checkout has uncommitted tracked changes; commit or stash them first", errs.Conflict)
	}
	return nil
}

// BehindMain returns the main checkout's commit and whether a worktree's
// branch lacks something of it.
func BehindMain(ctx context.Context, root, name string) (head string, behind bool, err error) {
	if _, err := WorktreePath(root, name); err != nil {
		return "", false, err
	}
	if head, err = gitRun(ctx, root, "rev-parse", "--verify", "HEAD"); err != nil {
		return "", false, fmt.Errorf("%w: %v", errs.Conflict, err)
	}
	head = strings.TrimSpace(head)
	n, err := gitRun(ctx, root, "rev-list", "--count", BranchPrefix+name+".."+head)
	if err != nil {
		return "", false, fmt.Errorf("%w: %v", errs.Conflict, err)
	}
	return head, strings.TrimSpace(n) != "0", nil
}

// UpdateWorktree merges a commit of the main checkout into a worktree's
// branch, in the worktree. It refuses uncommitted work there, and undoes a
// merge with conflicts.
func UpdateWorktree(ctx context.Context, root, name, commit string) error {
	dir, err := WorktreePath(root, name)
	if err != nil {
		return err
	}
	if err := topLevel(ctx, dir); err != nil {
		return err
	}
	if got := currentBranch(ctx, dir); got != BranchPrefix+name {
		return fmt.Errorf("%w: worktree %s is on branch %q, not %s", errs.Conflict, name, got, BranchPrefix+name)
	}
	if out, err := gitRun(ctx, dir, "status", "--porcelain"); err != nil {
		return fmt.Errorf("%w: %v", errs.Conflict, err)
	} else if strings.TrimSpace(out) != "" {
		return fmt.Errorf("%w: worktree %s has uncommitted files; commit them first", errs.Conflict, name)
	}
	// Not cut short: an unfinished merge would stay in the agent's worktree.
	ctx = context.WithoutCancel(ctx)
	out, err := gitRun(ctx, dir, "merge", "--no-edit", commit)
	if err == nil {
		return nil
	}
	if _, merging := gitRun(ctx, dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); merging == nil {
		_, _ = gitRun(ctx, dir, "merge", "--abort")
	}
	return fmt.Errorf("%w: worktree %s conflicts with main; merge main into its branch there, fix the conflicts and commit: %s", errs.Conflict, name, out)
}

// MergeWorktree merges branch tofu/<name> into the project's main checkout.
// It refuses if the main checkout has uncommitted tracked changes. On merge
// conflicts it immediately runs `git merge --abort` and returns errs.Conflict.
func MergeWorktree(ctx context.Context, root, name string, removeAfter bool) (MergeResult, error) {
	var res MergeResult
	root, err := NormalizeRoot(root)
	if err != nil {
		return res, err
	}
	if _, err := WorktreePath(root, name); err != nil {
		return res, err
	}
	if err := topLevel(ctx, root); err != nil {
		return res, err
	}

	have, err := ListWorktrees(ctx, root)
	if err != nil {
		return res, err
	}
	found := false
	for _, wt := range have {
		if wt.Name == name {
			found = true
			break
		}
	}
	if !found {
		return res, fmt.Errorf("%w: worktree %s", errs.NotFound, name)
	}

	if err := CleanMain(ctx, root); err != nil {
		return res, err
	}

	branch := BranchPrefix + name
	into := currentBranch(ctx, root)
	if into == "" {
		into = "HEAD"
	}

	out, err := gitRun(ctx, root, "merge", "--no-edit", branch)
	if err != nil {
		// Check if a merge is in progress (conflict) and abort immediately so
		// the main checkout is never left in a conflicted state.
		_, mergeHeadErr := gitRun(ctx, root, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
		isConflict := mergeHeadErr == nil ||
			strings.Contains(out, "CONFLICT") ||
			strings.Contains(out, "Automatic merge failed")
		if mergeHeadErr == nil {
			_, _ = gitRun(ctx, root, "merge", "--abort")
		}
		if isConflict {
			return res, fmt.Errorf("%w: merge conflict merging %s into %s: %s", errs.Conflict, branch, into, out)
		}
		return res, fmt.Errorf("%w: merge %s into %s failed: %s", errs.Conflict, branch, into, out)
	}

	if removeAfter {
		if err := RemoveWorktree(ctx, root, name, false); err != nil {
			return res, err
		}
	}

	res = MergeResult{
		Branch:  branch,
		Into:    into,
		Summary: strings.TrimSpace(out),
	}
	return res, nil
}

// WorktreeInfo summarizes a worktree's git state relative to the main checkout.
type WorktreeInfo struct {
	Commits int    `json:"commits"` // commits on tofu/<name> ahead of main HEAD
	Dirty   int    `json:"dirty"`   // uncommitted/untracked files inside the worktree
	Stat    string `json:"stat"`    // compact "+N -M" line summary
}

// WorktreeStatus inspects a Tofu worktree for commits ahead of main HEAD,
// uncommitted/untracked files, and a compact diffstat.
func WorktreeStatus(ctx context.Context, root, name string) (WorktreeInfo, error) {
	var info WorktreeInfo
	root, err := NormalizeRoot(root)
	if err != nil {
		return info, err
	}
	wtPath, err := WorktreePath(root, name)
	if err != nil {
		return info, err
	}
	if st, err := os.Stat(wtPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return info, fmt.Errorf("%w: worktree %s", errs.NotFound, name)
		}
		return info, err
	} else if !st.IsDir() {
		return info, fmt.Errorf("%w: worktree %s is not a folder", errs.Conflict, name)
	}
	branch := BranchPrefix + name
	if out, err := gitRun(ctx, root, "rev-list", "--count", "HEAD.."+branch); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(out)); err == nil && n > 0 {
			info.Commits = n
		}
	}
	if out, err := gitRun(ctx, wtPath, "status", "--porcelain"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) != "" {
				info.Dirty++
			}
		}
	}
	// Line diffstat from main HEAD (or merge-base) to current worktree state.
	baseRef := "HEAD"
	if mb, err := gitRun(ctx, root, "merge-base", "HEAD", branch); err == nil && strings.TrimSpace(mb) != "" {
		baseRef = strings.TrimSpace(mb)
	}
	if out, err := gitRun(ctx, wtPath, "diff", "--numstat", baseRef); err == nil {
		var add, del int
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) < 3 {
				continue
			}
			if a, err := strconv.Atoi(fields[0]); err == nil {
				add += a
			}
			if d, err := strconv.Atoi(fields[1]); err == nil {
				del += d
			}
		}
		if add > 0 || del > 0 {
			info.Stat = fmt.Sprintf("+%d -%d", add, del)
		}
	}
	return info, nil
}

func validateDiffRelPath(baseDir, relPath string) (string, error) {
	if strings.ContainsRune(relPath, 0) {
		return "", fmt.Errorf("%w: invalid path", errs.BadRequest)
	}
	if strings.HasPrefix(relPath, "-") {
		return "", fmt.Errorf("%w: path cannot start with '-'", errs.BadRequest)
	}
	if strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, `\`) ||
		filepath.VolumeName(relPath) != "" || strings.Contains(relPath, ":") {
		return "", fmt.Errorf("%w: path must be relative to the project", errs.BadRequest)
	}
	normalized := strings.ReplaceAll(relPath, `\`, "/")
	var parts []string
	for _, seg := range strings.Split(normalized, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", fmt.Errorf("%w: '..' is not allowed in path", errs.BadRequest)
		default:
			parts = append(parts, seg)
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("%w: invalid path", errs.BadRequest)
	}
	cleanRel := path.Join(parts...)
	if strings.HasPrefix(cleanRel, "-") {
		return "", fmt.Errorf("%w: path cannot start with '-'", errs.BadRequest)
	}
	abs := filepath.Join(baseDir, filepath.FromSlash(cleanRel))
	if !withinDir(baseDir, abs) {
		return "", fmt.Errorf("%w: path escapes project root", errs.BadRequest)
	}
	return cleanRel, nil
}

func currentBranch(ctx context.Context, dir string) string {
	if b, err := gitRun(ctx, dir, "symbolic-ref", "--short", "HEAD"); err == nil && b != "" {
		return b
	}
	if sha, err := gitRun(ctx, dir, "rev-parse", "--short", "HEAD"); err == nil {
		return sha
	}
	return ""
}

func runGitDiff(ctx context.Context, dir string, dst *limitedBuffer, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitenv.Env()
	var stderr bytes.Buffer
	cmd.Stdout = dst
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%w: git isn't installed", errs.Conflict)
		}
		return fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
	}
	return nil
}

func runGitBytes(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitenv.Env()
	return cmd.Output()
}

func collectDiffSummary(ctx context.Context, dir string, fileMap map[string]*DiffFile, revArg string, pathArgs []string) {
	baseArgs := []string{"diff", "--name-status", "-z"}
	if revArg != "" {
		baseArgs = append(baseArgs, revArg)
	}
	if out, err := runGitBytes(ctx, dir, append(baseArgs, pathArgs...)...); err == nil {
		parseNameStatusZ(out, fileMap)
	}

	numArgs := []string{"diff", "--numstat", "-z"}
	if revArg != "" {
		numArgs = append(numArgs, revArg)
	}
	if out, err := runGitBytes(ctx, dir, append(numArgs, pathArgs...)...); err == nil {
		parseNumstatZ(out, fileMap)
	}
}

func parseNameStatusZ(raw []byte, fileMap map[string]*DiffFile) {
	parts := bytes.Split(raw, []byte{0})
	for i := 0; i < len(parts); i++ {
		if len(parts[i]) == 0 {
			continue
		}
		code := string(parts[i])
		var p string
		if strings.HasPrefix(code, "R") || strings.HasPrefix(code, "C") {
			if i+2 >= len(parts) {
				break
			}
			i += 2
			p = string(parts[i])
		} else {
			if i+1 >= len(parts) {
				break
			}
			i++
			p = string(parts[i])
		}
		if p == "" || isTofuSkippedRel(p) {
			continue
		}
		status := mapDiffStatus(code)
		if existing, ok := fileMap[p]; ok {
			existing.Status = status
		} else {
			fileMap[p] = &DiffFile{Path: p, Status: status}
		}
	}
}

func parseNumstatZ(raw []byte, fileMap map[string]*DiffFile) {
	parts := bytes.Split(raw, []byte{0})
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) == 0 {
			continue
		}
		fields := strings.SplitN(string(rec), "\t", 3)
		if len(fields) < 3 {
			continue
		}
		added, _ := strconv.Atoi(fields[0])
		deleted, _ := strconv.Atoi(fields[1])
		p := fields[2]
		if p == "" {
			// Rename format in numstat -z: "<add>\t<del>\t\0<old>\0<new>\0"
			if i+2 >= len(parts) {
				break
			}
			i += 2
			p = string(parts[i])
		}
		if p == "" || isTofuSkippedRel(p) {
			continue
		}
		if existing, ok := fileMap[p]; ok {
			existing.Added = added
			existing.Deleted = deleted
		} else {
			fileMap[p] = &DiffFile{Path: p, Status: "modified", Added: added, Deleted: deleted}
		}
	}
}

func collectUntrackedFiles(ctx context.Context, dir string, fileMap map[string]*DiffFile, pathArgs []string) {
	args := append([]string{"status", "--porcelain=v1", "-uall", "-z"}, pathArgs...)
	out, err := runGitBytes(ctx, dir, args...)
	if err != nil {
		return
	}
	parts := bytes.Split(out, []byte{0})
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) < 4 {
			continue
		}
		x, y := rec[0], rec[1]
		p := filepath.ToSlash(string(rec[3:]))
		if x == 'R' || y == 'R' || x == 'C' || y == 'C' {
			i++
		}
		if x != '?' || y != '?' {
			continue
		}
		if p == "" || isTofuSkippedRel(p) {
			continue
		}
		if _, exists := fileMap[p]; exists {
			continue
		}
		added := countLinesIfSmallText(filepath.Join(dir, filepath.FromSlash(p)))
		fileMap[p] = &DiffFile{
			Path:   p,
			Status: "untracked",
			Added:  added,
		}
	}
}

func countLinesIfSmallText(p string) int {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxDiffBytes {
		return 0
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 || bytes.IndexByte(b, 0) >= 0 {
		return 0
	}
	n := bytes.Count(b, []byte{'\n'})
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}

func mapDiffStatus(code string) string {
	if code == "" {
		return "modified"
	}
	switch code[0] {
	case 'A':
		return "added"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	case 'C':
		return "copied"
	default:
		return "modified"
	}
}

type limitedBuffer struct {
	limit     int
	buf       bytes.Buffer
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if l.limit <= 0 {
		return l.buf.Write(p)
	}
	rem := l.limit - l.buf.Len()
	if rem <= 0 {
		if n > 0 {
			l.truncated = true
		}
		return n, nil
	}
	if n > rem {
		l.buf.Write(p[:rem])
		l.truncated = true
		return n, nil
	}
	l.buf.Write(p)
	return n, nil
}

func (l *limitedBuffer) String() string {
	b := l.buf.Bytes()
	if l.truncated {
		// Trim any incomplete trailing UTF-8 sequence created at the byte boundary.
		for len(b) > 0 && !utf8.Valid(b) {
			b = b[:len(b)-1]
		}
	}
	return string(b)
}
