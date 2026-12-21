package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
)

// DetectVCS reports "git" and the origin URL (credentials stripped) for a
// git working tree, or "", "" otherwise. It never touches the network.
func DetectVCS(ctx context.Context, root string) (vcs, remote string) {
	// .git is a directory in a normal clone and a file in a worktree.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "config", "--get", "remote.origin.url")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "MSYS_NO_PATHCONV=1")
	out, err := cmd.Output()
	if err != nil {
		return "git", "" // no origin, or git not installed
	}
	return "git", ScrubRemote(strings.TrimSpace(string(out)))
}

// ScrubRemote removes user info (tokens, passwords) from URL-style remotes.
// scp-style remotes (git@host:owner/repo) have no secret and are kept.
func ScrubRemote(remote string) string {
	if !strings.Contains(remote, "://") {
		return remote
	}
	u, err := url.Parse(remote)
	if err != nil {
		return "" // unparseable: don't risk storing a secret
	}
	if u.Scheme == "ssh" && u.User != nil && u.User.Username() == "git" {
		if _, hasPw := u.User.Password(); !hasPw {
			return u.String()
		}
	}
	u.User = nil
	return u.String()
}

// maxInitialGitFileBytes skips heavy binary assets (> 5 MB, e.g. .rbxl scenes,
// raw renders, large .fbx/.blend files) during 1-click local git init so
// non-git game/3D projects don't bloat .git or freeze on commit.
const maxInitialGitFileBytes = 5 << 20

const starterGitignore = `# Starter .gitignore created by Tofu (local git init)
# Worth versioning: source code, scripts (.luau, .ts, .py, .go), UI, configs, plans (.md, .json, .toml).
# Kept local (ignored): secrets, build caches, temp/lock files, and heavy binaries (> 5 MB).

# Secrets
.env
.env.*
!.env.example
*.pem
*.key

# Dependencies & build outputs
node_modules/
dist/
build/
out/
target/
__pycache__/
*.pyc

# OS, temp & editor backups
.DS_Store
Thumbs.db
*.tmp
*.bak
*.swp
*.log

# Game / 3D temporary locks & auto-backups
*.rbxl.lock
*.rbxlx.lock
*.blend1
*.blend2
`

// GitInitResult summarizes a 1-click local `git init` performed at the user's
// request.
type GitInitResult struct {
	Branch         string   `json:"branch"`
	CommittedFiles int      `json:"committed_files"`
	SkippedLarge   []string `json:"skipped_large,omitempty"`
	CreatedIgnore  bool     `json:"created_ignore,omitempty"`
}

// InitGit initializes a local git repository in root (never pushed anywhere),
// creates a safe starter .gitignore if missing, excludes heavy files (> 5 MB)
// in .git/info/exclude so large game/3D binaries stay local, and makes an
// initial commit so worktrees and diffs work right away.
func InitGit(ctx context.Context, root string) (GitInitResult, error) {
	var res GitInitResult
	root, err := NormalizeRoot(root)
	if err != nil {
		return res, err
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return res, fmt.Errorf("%w: this project already uses git", errs.Conflict)
	}
	if _, err := exec.LookPath("git"); err != nil {
		return res, fmt.Errorf("%w: git is not installed on this device", errs.Conflict)
	}
	if _, err := gitRun(ctx, root, "init", "-q", "-b", "main"); err != nil {
		if _, err2 := gitRun(ctx, root, "init", "-q"); err2 != nil {
			return res, fmt.Errorf("%w: git init failed: %v", errs.Conflict, err2)
		}
	}
	if err := exclude(ctx, root); err != nil {
		return res, err
	}
	_ = appendLocalExcludes(ctx, root, []string{"/.tofu/attachments/"}, "")

	ignorePath := filepath.Join(root, ".gitignore")
	if _, err := os.Stat(ignorePath); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(ignorePath, []byte(starterGitignore), 0o644); err == nil {
			res.CreatedIgnore = true
		}
	}

	// Exclude files larger than 5 MB locally so large 3D/game binaries aren't
	// duplicated inside .git.
	large := findLargeFiles(root, maxInitialGitFileBytes, 50)
	if len(large) > 0 {
		excludeLines := make([]string, 0, len(large))
		for _, rel := range large {
			excludeLines = append(excludeLines, "/"+rel)
		}
		_ = appendLocalExcludes(ctx, root, excludeLines, "# Large files (> 5 MB) kept local by Tofu")
		res.SkippedLarge = large
	}

	if _, err := gitRun(ctx, root, "add", "-A"); err != nil {
		return res, fmt.Errorf("%w: git add failed: %v", errs.Conflict, err)
	}
	if staged, err := gitRun(ctx, root, "diff", "--cached", "--name-only"); err == nil && strings.TrimSpace(staged) != "" {
		for _, line := range strings.Split(staged, "\n") {
			if strings.TrimSpace(line) != "" {
				res.CommittedFiles++
			}
		}
	}

	commitArgs := []string{}
	if name, err := gitRun(ctx, root, "config", "user.name"); err != nil || strings.TrimSpace(name) == "" {
		commitArgs = append(commitArgs, "-c", "user.name=Tofu Local")
	}
	if email, err := gitRun(ctx, root, "config", "user.email"); err != nil || strings.TrimSpace(email) == "" {
		commitArgs = append(commitArgs, "-c", "user.email=tofu@local")
	}
	commitArgs = append(commitArgs, "commit", "--allow-empty", "-q", "-m", "chore: initialize local git repository (Tofu)")
	if _, err := gitRun(ctx, root, commitArgs...); err != nil {
		return res, fmt.Errorf("%w: initial commit failed: %v", errs.Conflict, err)
	}
	res.Branch = currentBranch(ctx, root)
	if res.Branch == "" {
		res.Branch = "main"
	}
	return res, nil
}

func findLargeFiles(root string, threshold int64, limit int) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".tofu" || files.DefaultIgnore[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() <= threshold {
			return nil
		}
		if rel, err := filepath.Rel(root, p); err == nil {
			out = append(out, filepath.ToSlash(rel))
			if len(out) >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	return out
}

func appendLocalExcludes(ctx context.Context, root string, lines []string, header string) error {
	if len(lines) == 0 {
		return nil
	}
	dir, err := git(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	p := filepath.Join(filepath.FromSlash(dir), "info", "exclude")
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	have := map[string]bool{}
	for l := range strings.SplitSeq(string(b), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var add []string
	for _, l := range lines {
		if !have[l] {
			add = append(add, l)
		}
	}
	if len(add) == 0 {
		return nil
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
		_, _ = f.WriteString("\n")
	}
	if header != "" && !have[header] {
		_, _ = f.WriteString(header + "\n")
	}
	for _, l := range add {
		if _, err := f.WriteString(l + "\n"); err != nil {
			return err
		}
	}
	return nil
}
