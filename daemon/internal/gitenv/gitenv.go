// Package gitenv is the environment Tofu runs git with.
package gitenv

import "os"

// Env never asks for a password and takes no optional locks: a plain
// `git status` or `git diff` rewrites the index, and while Tofu looks at a
// worktree that makes the agent's own `git add` or `git commit` there fail on
// index.lock (ADR 0049).
func Env() []string {
	return append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "MSYS_NO_PATHCONV=1")
}
