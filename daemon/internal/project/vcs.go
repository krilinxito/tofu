package project

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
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
