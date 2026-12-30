package board

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Head is the commit dir is on, "" outside a git repository.
func Head(ctx context.Context, dir string) string {
	out, _ := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD")
	return strings.TrimSpace(out)
}

// checkWork refuses to finish a task whose work isn't in dir (nothing changed
// since it was claimed), or, with MustCommit, isn't committed in its worktree.
func checkWork(ctx context.Context, dir string, c Card, o DoneOpts) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, ok := runGit(ctx, dir, "status", "--porcelain", "--untracked-files=normal")
	if !ok {
		return nil // not a git repository
	}
	dirty := dirtyFiles(status)
	if len(dirty) == 0 && c.Base != "" && !o.NoChanges && Head(ctx, dir) == c.Base {
		hint := ""
		if out, _ := runGit(ctx, dir, "branch", "--no-merged", "HEAD", "--list", "tofu/*", "--format=%(refname:short)"); strings.TrimSpace(out) != "" {
			hint = " Not merged yet: " + strings.Join(capSlice(strings.Fields(out), 6), ", ") + "."
		}
		return fmt.Errorf("%w: nothing changed in this checkout since task %s was claimed, so there is nothing to verify.%s Merge the work first (`tofu team merge`), or say the task needed no file changes (`--no-changes`, MCP no_changes)",
			errs.Conflict, c.ID, hint)
	}
	if o.MustCommit && len(dirty) > 0 {
		branch, _ := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
		if branch = strings.TrimSpace(branch); strings.HasPrefix(branch, "tofu/") {
			return fmt.Errorf("%w: commit your work on %s first, then mark the task done. Not committed: %s",
				errs.Conflict, branch, strings.Join(capSlice(dirty, 6), ", "))
		}
	}
	return nil
}

// dirtyFiles reads `git status --porcelain`, without Tofu's own files.
func dirtyFiles(status string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(status, "\r\n", "\n"), "\n") {
		if len(l) < 4 {
			continue
		}
		if f := strings.Trim(l[3:], `"`); f != ".tofu" && !strings.HasPrefix(f, ".tofu/") {
			out = append(out, f)
		}
	}
	return out
}
