package integrate

import (
	"bytes"
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed tofu-skill/SKILL.md
var DefaultSkill []byte

// SkillName is the folder name of Tofu's built-in skill installed for agents.
const SkillName = "tofu"

// skillMarker marks a SKILL.md managed by Tofu so updates can refresh it
// automatically without overwriting a user-authored custom skill.
var skillMarker = []byte("<!-- tofu-bundled-skill:")

// SkillPath returns the SKILL.md path for an agent kind.
func (g Integrator) SkillPath(kind string) string {
	switch kind {
	case "claude":
		dir := g.ClaudeDir
		if dir == "" {
			dir = filepath.Join(g.Home, ".claude")
		}
		return filepath.Join(dir, "skills", SkillName, "SKILL.md")
	case "agy":
		return filepath.Join(g.Home, ".gemini", "config", "skills", SkillName, "SKILL.md")
	default:
		return ""
	}
}

func (g Integrator) agentConfigRoot(kind string) string {
	switch kind {
	case "claude":
		if g.ClaudeDir != "" {
			return g.ClaudeDir
		}
		return filepath.Join(g.Home, ".claude")
	case "agy":
		return filepath.Join(g.Home, ".gemini")
	default:
		return ""
	}
}

// EnsureSkill installs (or refreshes) the bundled Tofu skill for kind, or
// removes it when remove is true. User-edited skills without Tofu's bundled
// marker are never overwritten or removed. Symlinks are refused.
func (g Integrator) EnsureSkill(kind string, remove bool) (Change, error) {
	path := g.SkillPath(kind)
	if path == "" {
		return Change{}, nil
	}
	skillDir := filepath.Dir(path)
	skillsRoot := filepath.Dir(skillDir)
	for _, p := range []string{skillsRoot, skillDir, path} {
		if st, err := os.Lstat(p); err == nil {
			if st.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				return Change{Path: path}, errors.New("refusing to write through link: " + p)
			}
		} else if !os.IsNotExist(err) {
			return Change{Path: path}, err
		}
	}

	cur, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return Change{Path: path}, err
	}

	if remove {
		if !exists || !bytes.Contains(cur, skillMarker) {
			return Change{Path: path, Changed: false}, nil
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return Change{Path: path}, err
		}
		_ = os.Remove(skillDir) // remove empty folder if nothing else inside
		return Change{Path: path, Changed: true}, nil
	}

	if exists {
		if bytes.Equal(cur, DefaultSkill) {
			return Change{Path: path, Changed: false}, nil
		}
		if !bytes.Contains(cur, skillMarker) {
			// User customized their own tofu skill; leave it alone.
			return Change{Path: path, Changed: false}, nil
		}
		if err := os.WriteFile(path+BackupSuffix, cur, 0o644); err != nil {
			return Change{Path: path}, err
		}
	}
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return Change{Path: path}, err
	}
	if err := writeAtomic(path, DefaultSkill, 0o644); err != nil {
		return Change{Path: path}, err
	}
	return Change{Path: path, Changed: true}, nil
}

// EnsureDefaultSkills installs the bundled Tofu skill for every supported
// agent (claude, agy) that is present on this machine (CLI found on PATH or
// its config directory already exists).
func EnsureDefaultSkills(home, claudeDir string, kinds []string) []Change {
	if home == "" {
		return nil
	}
	g := Integrator{Home: home, ClaudeDir: claudeDir}
	var out []Change
	for _, kind := range kinds {
		if g.SkillPath(kind) == "" {
			continue
		}
		_, inPath := exec.LookPath(kind)
		_, hasDir := os.Stat(g.agentConfigRoot(kind))
		if inPath != nil && hasDir != nil {
			continue
		}
		if ch, err := g.EnsureSkill(kind, false); err == nil && ch.Changed {
			out = append(out, ch)
		}
	}
	return out
}
