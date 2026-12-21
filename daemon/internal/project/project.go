// Package project manages registered project folders (DESIGN §10.0, ADR 0004).
package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// ScratchSlug is the built-in project for quick chats.
const ScratchSlug = "scratch"

type Manager struct {
	st          *store.Store
	scratchRoot string
	now         func() time.Time
}

func NewManager(st *store.Store, scratchRoot string) *Manager {
	return &Manager{st: st, scratchRoot: scratchRoot, now: time.Now}
}

// Bootstrap registers the Scratch project and imports config.toml projects.
// Config projects whose folder is missing are skipped with a warning.
func (m *Manager) Bootstrap(ctx context.Context, fromConfig []config.Project) error {
	if err := os.MkdirAll(m.scratchRoot, 0o755); err != nil {
		return fmt.Errorf("scratch folder: %w", err)
	}
	if err := m.upsert(ctx, ScratchSlug, "Scratch", m.scratchRoot, store.SourceBuiltin); err != nil {
		return err
	}
	for _, p := range fromConfig {
		if p.Slug == ScratchSlug {
			slog.Warn("config project uses the reserved slug; skipped", "slug", p.Slug)
			continue
		}
		root, err := NormalizeRoot(p.Root)
		if err != nil {
			slog.Warn("config project skipped", "slug", p.Slug, "err", err)
			continue
		}
		if err := m.upsert(ctx, p.Slug, p.Slug, root, store.SourceConfig); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) upsert(ctx context.Context, slug, name, root, source string) error {
	vcs, remote := DetectVCS(ctx, root)
	return m.st.UpsertProject(ctx, store.Project{
		ID: slug, Name: name, Root: root, Source: source, VCS: vcs, Remote: remote, CreatedAt: m.now().Unix(),
	})
}

func (m *Manager) List(ctx context.Context) ([]store.Project, error) {
	ps, err := m.st.ListProjects(ctx)
	for i := range ps {
		ps[i] = m.recheck(ctx, ps[i])
	}
	return ps, err
}

func (m *Manager) Get(ctx context.Context, slug string) (store.Project, error) {
	p, err := m.st.GetProject(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return p, fmt.Errorf("%w: unknown project %q", errs.NotFound, slug)
	}
	if err != nil {
		return p, err
	}
	return m.recheck(ctx, p), nil
}

// recheck notices a project that became a git repository after it was
// added (git init, a clone into it) or stopped being one: a folder that
// once had no .git kept saying so, and worktrees stayed off for it.
func (m *Manager) recheck(ctx context.Context, p store.Project) store.Project {
	_, err := os.Stat(filepath.Join(p.Root, ".git"))
	if (err == nil) == (p.VCS == "git") {
		return p
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return p // unreadable for now: leave it as it was
	}
	vcs, remote := DetectVCS(ctx, p.Root)
	if err := m.st.SetProjectVCS(ctx, p.ID, vcs, remote); err != nil {
		slog.Warn("project vcs not saved", "project", p.ID, "err", err)
	}
	p.VCS, p.Remote = vcs, remote
	return p
}

// Add registers an existing folder. Adding the same folder again returns the
// existing project. slug is optional (derived from the folder name).
func (m *Manager) Add(ctx context.Context, root, slug string) (store.Project, error) {
	root, err := NormalizeRoot(root)
	if err != nil {
		return store.Project{}, err
	}
	if slug != "" && !config.ValidSlug(slug) {
		return store.Project{}, fmt.Errorf("%w: slug %q: use lowercase letters, digits and '-'", errs.BadRequest, slug)
	}
	existing, err := m.st.ListProjects(ctx)
	if err != nil {
		return store.Project{}, err
	}
	taken := map[string]bool{}
	for _, p := range existing {
		if samePath(p.Root, root) {
			return m.recheck(ctx, p), nil
		}
		taken[p.ID] = true
	}
	switch {
	case slug != "" && taken[slug]:
		return store.Project{}, fmt.Errorf("%w: project %q already exists", errs.Conflict, slug)
	case slug == "":
		slug = uniqueSlug(Slugify(filepath.Base(root)), taken)
	}
	if err := m.upsert(ctx, slug, filepath.Base(root), root, store.SourceAPI); err != nil {
		return store.Project{}, err
	}
	return m.st.GetProject(ctx, slug)
}

// InitGit initializes a local git repository in the project folder and
// updates its stored VCS status.
func (m *Manager) InitGit(ctx context.Context, slug string) (store.Project, GitInitResult, error) {
	p, err := m.Get(ctx, slug)
	if err != nil {
		return store.Project{}, GitInitResult{}, err
	}
	res, err := InitGit(ctx, p.Root)
	if err != nil {
		return p, res, err
	}
	p = m.recheck(ctx, p)
	return p, res, nil
}

// Archive puts a project away in the clients' lists, or brings it back.
// Its sessions, agents and files are left as they are; Scratch and
// projects from config.toml can be archived too.
func (m *Manager) Archive(ctx context.Context, slug string, archived bool) (store.Project, error) {
	if _, err := m.Get(ctx, slug); err != nil {
		return store.Project{}, err
	}
	if err := m.st.SetProjectArchived(ctx, slug, archived); err != nil {
		return store.Project{}, err
	}
	return m.Get(ctx, slug)
}

// Remove unregisters a project and its session history. Files are never touched.
func (m *Manager) Remove(ctx context.Context, slug string) error {
	p, err := m.Get(ctx, slug)
	if err != nil {
		return err
	}
	switch p.Source {
	case store.SourceBuiltin:
		return fmt.Errorf("%w: %q is built in", errs.Conflict, slug)
	case store.SourceConfig:
		return fmt.Errorf("%w: %q is defined in config.toml; remove it there", errs.Conflict, slug)
	}
	n, err := m.st.CountLiveSessions(ctx, slug)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %q has %d live session(s); end them first", errs.Conflict, slug, n)
	}
	return m.st.DeleteProject(ctx, slug)
}

// NormalizeRoot validates a project folder: absolute, local (no UNC), an
// existing directory. It returns the cleaned path.
func NormalizeRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("%w: empty path", errs.BadRequest)
	}
	if strings.HasPrefix(root, `\\`) || strings.HasPrefix(root, "//") {
		return "", fmt.Errorf("%w: network (UNC) paths are not allowed: %s", errs.BadRequest, root)
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("%w: path must be absolute: %s", errs.BadRequest, root)
	}
	root = filepath.Clean(root)
	st, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("%w: %s does not exist", errs.BadRequest, root)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("%w: %s is not a folder", errs.BadRequest, root)
	}
	return root, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify turns a folder name into a valid project slug.
func Slugify(name string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 36 {
		s = strings.TrimRight(s[:36], "-")
	}
	if s == "" {
		s = "project"
	}
	return s
}

func uniqueSlug(base string, taken map[string]bool) string {
	if !taken[base] && base != ScratchSlug {
		return base
	}
	for i := 2; ; i++ {
		s := fmt.Sprintf("%s-%d", base, i)
		if !taken[s] {
			return s
		}
	}
}
