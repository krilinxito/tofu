package project

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/gitenv"
)

// Worktrees live inside the project, so the file API shows them without a
// new root (AGENTS.md rule 5), and are kept out of git with the repository's
// local exclude file, never with a committed .gitignore.
const worktreeDir = ".tofu/worktrees"

// BranchPrefix starts the name of every branch Tofu makes.
const BranchPrefix = "tofu/"

var worktreeName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Worktree is a git worktree Tofu made for a project.
type Worktree struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// WorktreePath is where the worktree `name` of a project goes. The name is
// a short lowercase word, so the path can't leave the project.
func WorktreePath(root, name string) (string, error) {
	if !worktreeName.MatchString(name) {
		return "", fmt.Errorf("%w: a worktree name has lowercase letters, digits and -, 40 at most", errs.BadRequest)
	}
	p := filepath.Join(root, filepath.FromSlash(worktreeDir), name)
	if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: worktree outside the project", errs.BadRequest)
	}
	return p, nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitenv.Env()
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

// topLevel checks that root is the top of a git repository.
func topLevel(ctx context.Context, root string) error {
	top, err := git(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil || !samePath(filepath.Clean(filepath.FromSlash(top)), filepath.Clean(root)) {
		return fmt.Errorf("%w: worktrees need the project to be the top folder of a git repository", errs.Conflict)
	}
	return nil
}

// AddWorktree makes the worktree `name` on branch tofu/<name>, from the
// current commit, or returns it if it exists.
func AddWorktree(ctx context.Context, root, name string) (Worktree, error) {
	p, err := WorktreePath(root, name)
	if err != nil {
		return Worktree{}, err
	}
	if err := topLevel(ctx, root); err != nil {
		return Worktree{}, err
	}
	w := Worktree{Name: name, Path: p, Branch: BranchPrefix + name}
	have, err := ListWorktrees(ctx, root)
	if err != nil {
		return w, err
	}
	for _, x := range have {
		if x.Name == name {
			return x, nil
		}
	}
	if err := exclude(ctx, root); err != nil {
		return w, err
	}
	args := []string{"worktree", "add", "-b", w.Branch, p}
	if _, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "refs/heads/"+w.Branch); err == nil {
		args = []string{"worktree", "add", p, w.Branch} // the branch is left from before
	}
	if out, err := git(ctx, root, args...); err != nil {
		if strings.Contains(out, "invalid reference") || strings.Contains(out, "not a valid object") {
			return w, fmt.Errorf("%w: the repository has no commit to start a worktree from", errs.Conflict)
		}
		return w, fmt.Errorf("%w: %v", errs.Conflict, err)
	}
	return w, nil
}

// exclude keeps the worktrees folder out of the project's own git status.
func exclude(ctx context.Context, root string) error {
	dir, err := git(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	p := filepath.Join(filepath.FromSlash(dir), "info", "exclude")
	line := "/" + worktreeDir + "/"
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for l := range strings.SplitSeq(string(b), "\n") {
		if strings.TrimSpace(l) == line {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(b) > 0 && !strings.HasSuffix(string(b), "\n") {
		line = "\n" + line
	}
	_, err = f.WriteString(line + "\n")
	return err
}

// ListWorktrees returns the worktrees Tofu made for a project.
func ListWorktrees(ctx context.Context, root string) ([]Worktree, error) {
	out, err := git(ctx, root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errs.Conflict, err)
	}
	base := filepath.Join(root, filepath.FromSlash(worktreeDir))
	list := []Worktree{}
	var cur *Worktree
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		key, val, _ := strings.Cut(sc.Text(), " ")
		switch key {
		case "worktree":
			cur = nil
			p := filepath.Clean(filepath.FromSlash(val))
			if samePath(filepath.Dir(p), base) && worktreeName.MatchString(filepath.Base(p)) {
				list = append(list, Worktree{Name: filepath.Base(p), Path: p})
				cur = &list[len(list)-1]
			}
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(val, "refs/heads/")
			}
		}
	}
	return list, nil
}

// RemoveWorktree takes a worktree away and keeps its branch. Without force
// git refuses if it has changes nobody committed.
func RemoveWorktree(ctx context.Context, root, name string, force bool) error {
	p, err := WorktreePath(root, name)
	if err != nil {
		return err
	}
	have, err := ListWorktrees(ctx, root)
	if err != nil {
		return err
	}
	if !hasWorktreeNamed(have, name) {
		return fmt.Errorf("%w: worktree %s", errs.NotFound, name)
	}
	args := []string{"worktree", "remove", p}
	if force {
		args = []string{"worktree", "remove", "--force", p}
	}
	var lastErr error
	for attempt := range 4 {
		out, err := git(ctx, root, args...)
		if err == nil {
			return nil
		}
		if strings.Contains(out, "modified or untracked") {
			return fmt.Errorf("%w: the worktree has changes nobody committed", errs.Conflict)
		}
		lastErr = err
		if !isTransientWorktreeLock(out) || attempt == 3 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(150*(attempt+1)) * time.Millisecond):
		}
		// On Windows, a failed `git worktree remove` can unregister the worktree
		// (deleting its `.git` file) before failing to delete the locked directory.
		// If git no longer lists it, clean up the validated worktree folder directly.
		if still, lerr := ListWorktrees(ctx, root); lerr == nil && !hasWorktreeNamed(still, name) {
			if rmErr := os.RemoveAll(p); rmErr == nil {
				_, _ = git(ctx, root, "worktree", "prune")
				return nil
			}
		}
	}
	return fmt.Errorf("%w: %v", errs.Conflict, lastErr)
}

func hasWorktreeNamed(list []Worktree, name string) bool {
	for _, x := range list {
		if x.Name == name {
			return true
		}
	}
	return false
}

func isTransientWorktreeLock(out string) bool {
	low := strings.ToLower(out)
	return strings.Contains(low, "permission denied") ||
		strings.Contains(low, "access is denied") ||
		strings.Contains(low, "directory not empty") ||
		strings.Contains(low, "device or resource busy") ||
		strings.Contains(low, "being used by another process")
}

// WorktreeSlug makes a worktree name from free text, such as a card's
// title: lower case ASCII letters, digits and dashes, at most 40. It may
// return "" when nothing usable is left.
func WorktreeSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 40 {
			break
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-")
	}
	return out
}

// ExcludeWorktrees lists Tofu's worktrees folder in the repository's
// .git/info/exclude, for `tofu init`.
func ExcludeWorktrees(ctx context.Context, root string) error { return exclude(ctx, root) }
