package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Create makes a new folder `name` inside parent, optionally runs `git init`
// in it, and registers it as a project. parent must already be checked by
// the caller (the API confines it to the user's home, ADR 0006).
func (m *Manager) Create(ctx context.Context, parent, name string, git bool) (store.Project, error) {
	name = strings.TrimSpace(name)
	if err := ValidFolderName(name); err != nil {
		return store.Project{}, err
	}
	dir := filepath.Join(parent, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return store.Project{}, fmt.Errorf("%w: %s already exists", errs.Conflict, dir)
		}
		return store.Project{}, fmt.Errorf("create folder: %w", err)
	}
	if git {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "git", "init", "-q", dir).CombinedOutput(); err != nil {
			os.RemoveAll(dir) // we just made it and it holds only git's files
			return store.Project{}, fmt.Errorf("git init: %v %s", err, strings.TrimSpace(string(out)))
		}
	}
	return m.Add(ctx, dir, "")
}

var reservedNames = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

func init() {
	for i := 1; i <= 9; i++ {
		reservedNames[fmt.Sprintf("COM%d", i)] = true
		reservedNames[fmt.Sprintf("LPT%d", i)] = true
	}
}

// ValidFolderName accepts names that are safe as a single folder on
// Windows, macOS and Linux.
func ValidFolderName(name string) error {
	bad := func(why string) error { return fmt.Errorf("%w: folder name %q %s", errs.BadRequest, name, why) }
	switch {
	case name == "" || len(name) > 100:
		return bad("must be 1–100 characters")
	case name == "." || name == "..":
		return bad("is not allowed")
	case strings.ContainsAny(name, `<>:"/\|?*`):
		return bad(`can't contain < > : " / \ | ? *`)
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " "):
		return bad("can't end with a dot or space")
	case strings.HasPrefix(name, "."):
		return bad("can't start with a dot")
	}
	for _, r := range name {
		if r < 32 {
			return bad("has control characters")
		}
	}
	base := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	if reservedNames[base] {
		return bad("is reserved on Windows")
	}
	return nil
}
