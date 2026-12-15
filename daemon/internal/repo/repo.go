// Package repo prepares a project's folder for Tofu and brings one back on
// another device (`tofu init`, `tofu restore`, DESIGN §10.3, §19). What it
// writes lives in the project's .tofu folder and travels with git.
package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/krilinxito/tofu/daemon/internal/project"
)

// Settings is .tofu/project.toml. Unknown keys are ignored.
type Settings struct {
	Name         string   `toml:"name"`
	DefaultAgent string   `toml:"default_agent"`
	Requires     []string `toml:"requires"` // device tags a session needs, such as "adobe"
}

// Layout is .tofu/layout.json: the sessions to open again on another device.
type Layout struct {
	Sessions []LayoutSession `json:"sessions"`
}

type LayoutSession struct {
	Title  string        `json:"title"`
	Agents []LayoutAgent `json:"agents"`
}

type LayoutAgent struct {
	Kind     string `json:"kind"`
	Worktree string `json:"worktree,omitempty"`
}

const gitattributes = ".tofu/** text eol=lf"

// Init creates what a project's .tofu folder needs, keeping whatever is
// already there, and returns the paths it created or changed (relative,
// '/'-separated). Running it again changes nothing.
func Init(ctx context.Context, root, name string) ([]string, error) {
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	var done []string
	create := func(rel, body string) error {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = f.WriteString(body)
		if err = errors.Join(err, f.Close()); err == nil {
			done = append(done, rel)
		}
		return err
	}
	steps := []struct{ rel, body string }{
		{".tofu/project.toml", fmt.Sprintf("# Tofu's settings for this project (DESIGN §10.3).\nname = %q\ndefault_agent = \"claude\"\n# requires = [\"adobe\"]   # device tags a session here needs\n", name)},
		{".tofu/roadmap.md", "# Roadmap\n\n## Next\n- [ ] \n"},
		{".tofu/cards/.gitkeep", ""},
	}
	for _, s := range steps {
		if err := create(s.rel, s.body); err != nil {
			return done, err
		}
	}
	changed, err := addLine(filepath.Join(root, ".gitattributes"), gitattributes)
	if err != nil {
		return done, err
	}
	if changed {
		done = append(done, ".gitattributes")
	}
	if isGit(ctx, root) {
		if err := project.ExcludeWorktrees(ctx, root); err != nil {
			return done, err
		}
	}
	return done, nil
}

// addLine appends a line to a text file unless it is there already.
func addLine(p, line string) (bool, error) {
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	for l := range strings.SplitSeq(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) == line {
			return false, nil
		}
	}
	if len(b) > 0 && !strings.HasSuffix(string(b), "\n") {
		line = "\n" + line
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return false, err
	}
	_, err = f.WriteString(line + "\n")
	return true, errors.Join(err, f.Close())
}

func isGit(ctx context.Context, root string) bool {
	out, err := gitIn(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	a, _ := filepath.Abs(root)
	return strings.EqualFold(filepath.Clean(filepath.FromSlash(out)), filepath.Clean(a))
}

func gitIn(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "MSYS_NO_PATHCONV=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// ReadSettings reads .tofu/project.toml; a project without one has none.
func ReadSettings(root string) (Settings, error) {
	var s Settings
	_, err := toml.DecodeFile(filepath.Join(root, ".tofu", "project.toml"), &s)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf(".tofu/project.toml: %w", err)
	}
	return s, nil
}

// Missing lists the tags a project requires that a device lacks.
func (s Settings) Missing(tags []string) []string {
	var out []string
	for _, r := range s.Requires {
		if !slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, r) }) {
			out = append(out, r)
		}
	}
	return out
}

var validKind = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)

// ReadLayout reads .tofu/layout.json; entries that make no sense are
// dropped.
func ReadLayout(root string) (Layout, error) {
	var l Layout
	b, err := os.ReadFile(filepath.Join(root, ".tofu", "layout.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return Layout{}, fmt.Errorf(".tofu/layout.json: %w", err)
	}
	var ok []LayoutSession
	for _, s := range l.Sessions {
		var agents []LayoutAgent
		for _, a := range s.Agents {
			if validKind.MatchString(a.Kind) && (a.Worktree == "" || project.WorktreeSlug(a.Worktree) == a.Worktree) {
				agents = append(agents, a)
			}
		}
		if len(agents) > 0 {
			s.Agents = agents
			ok = append(ok, s)
		}
	}
	l.Sessions = ok
	return l, nil
}

// WriteLayout saves the layout, replacing the old one.
func WriteLayout(root string, l Layout) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, ".tofu"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ".tofu", "layout.json"), append(b, '\n'), 0o644)
}

// Fetch brings a project here: a folder that exists is updated with a
// fast-forward pull when it has a remote; anything else is cloned into
// dir. It returns the project's folder and whether it was cloned.
func Fetch(ctx context.Context, src, dir string) (root string, cloned bool, err error) {
	if st, err := os.Stat(src); err == nil && st.IsDir() {
		root, _ = filepath.Abs(src)
		if !isGit(ctx, root) {
			return root, false, nil
		}
		if remote, _ := gitIn(ctx, root, "remote"); remote == "" {
			return root, false, nil
		}
		if _, err := gitIn(ctx, root, "pull", "--ff-only"); err != nil {
			return root, false, err
		}
		return root, false, nil
	}
	if strings.HasPrefix(src, "-") {
		return "", false, fmt.Errorf("not a repository: %s", src)
	}
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(filepath.ToSlash(src), "/")), ".git")
	if i := strings.LastIndexAny(name, ":/"); i >= 0 {
		name = name[i+1:]
	}
	if name == "" || name == "." || name == ".." {
		return "", false, fmt.Errorf("can't name a folder after %s", src)
	}
	root, err = filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return "", false, err
	}
	if _, err := os.Stat(root); err == nil {
		return root, false, fmt.Errorf("%s exists: pass it instead of the address to update it", root)
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--", src, root)
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr // git asks for credentials itself
	if err := cmd.Run(); err != nil {
		return root, false, fmt.Errorf("git clone: %w", err)
	}
	return root, true, nil
}
