package ext

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const (
	maxFiles = 200
	maxBytes = 5 << 20
)

// File is one file of a skill: a '/'-separated path inside its folder.
type File struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}

func (m *Manager) skillsDir(agent string) string {
	if agent == Claude {
		return filepath.Join(m.claudeDir(), "skills")
	}
	return filepath.Join(m.Home, ".gemini", "config", "skills")
}

// skills lists an agent's own skills, plus the ones it syncs itself
// (Claude's skills/synced/<bucket>/<name>) as managed.
func (m *Manager) skills(agent string) ([]Item, error) {
	dir := m.skillsDir(agent)
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, e := range ents {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if agent == Claude && name == "synced" {
			out = append(out, synced(filepath.Join(dir, name))...)
			continue
		}
		if !validName.MatchString(name) {
			continue
		}
		files, err := readTree(filepath.Join(dir, name))
		desc := ""
		if err == nil {
			desc = description(files)
		}
		if desc == "" && err != nil {
			desc = err.Error()
		}
		out = append(out, Item{Agent: agent, Type: Skill, Name: name, Description: desc, Hash: hashFiles(files)})
	}
	return out, nil
}

func synced(root string) []Item {
	var out []Item
	buckets, _ := os.ReadDir(root)
	for _, b := range buckets {
		if !b.IsDir() || strings.HasPrefix(b.Name(), ".") {
			continue
		}
		skills, _ := os.ReadDir(filepath.Join(root, b.Name()))
		for _, s := range skills {
			if s.IsDir() && !strings.HasPrefix(s.Name(), ".") {
				out = append(out, Item{Agent: Claude, Type: Skill, Name: s.Name(), Managed: "synced"})
			}
		}
	}
	return out
}

// description reads SKILL.md's front matter description, folded lines too.
func description(files []File) string {
	i := slices.IndexFunc(files, func(f File) bool { return strings.EqualFold(f.Path, "SKILL.md") })
	if i < 0 {
		return ""
	}
	text := strings.ReplaceAll(string(files[i].Data), "\r\n", "\n")
	head, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return ""
	}
	head, _, _ = strings.Cut(head, "\n---")
	var desc []string
	in := false
	for _, l := range strings.Split(head, "\n") {
		if v, ok := strings.CutPrefix(l, "description:"); ok {
			in = true
			v = strings.Trim(strings.TrimSpace(v), `"'>|`)
			if v != "" {
				desc = append(desc, v)
			}
			continue
		}
		if in && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) {
			desc = append(desc, strings.TrimSpace(l))
			continue
		}
		in = false
	}
	d := strings.Join(desc, " ")
	if len(d) > 300 {
		d = d[:300] + "…"
	}
	return d
}

// readTree reads a skill's folder: regular files only (links are
// skipped), within the limits.
func readTree(root string) ([]File, error) {
	var files []File
	total := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		total += len(b)
		if len(files) >= maxFiles || total > maxBytes {
			return fmt.Errorf("%w: too big to share (at most %d files and %d MB)", errs.Conflict, maxFiles, maxBytes>>20)
		}
		files = append(files, File{Path: filepath.ToSlash(rel), Data: b})
		return nil
	})
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, err
}

func hashFiles(files []File) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%d\x00", f.Path, len(f.Data))
		h.Write(f.Data)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func (m *Manager) readSkill(agent, name string) ([]File, error) {
	p := filepath.Join(m.skillsDir(agent), name)
	st, err := os.Lstat(p)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%w: no skill %s", errs.NotFound, name)
	}
	files, err := readTree(p)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(files, func(f File) bool { return strings.EqualFold(f.Path, "SKILL.md") }) {
		return nil, fmt.Errorf("%w: %s has no SKILL.md", errs.Conflict, name)
	}
	return files, nil
}

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

// cleanPath checks a file path sent by another device (S5): relative,
// '/'-separated, no '..', nothing Windows reads as a device or a stream.
func cleanPath(p string) error {
	if p == "" || len(p) > 400 || strings.ContainsAny(p, "\\:\x00*?\"<>|") || strings.HasPrefix(p, "/") {
		return fmt.Errorf("%w: invalid file path %q", errs.BadRequest, p)
	}
	for _, seg := range strings.Split(p, "/") {
		base := strings.ToLower(strings.SplitN(seg, ".", 2)[0])
		if seg == "" || seg == "." || seg == ".." || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") ||
			reserved[base] || (len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '0' && base[3] <= '9') {
			return fmt.Errorf("%w: invalid file path %q", errs.BadRequest, p)
		}
	}
	return nil
}

// installSkill writes a skill's folder in one step: the files go to a new
// folder first, the old one (if any) is moved to the backups, then the new
// one takes its name.
func (m *Manager) installSkill(agent, name string, files []File, replace bool) error {
	if len(files) == 0 || len(files) > maxFiles {
		return fmt.Errorf("%w: a skill has 1 to %d files", errs.BadRequest, maxFiles)
	}
	total := 0
	seen := map[string]bool{}
	for _, f := range files {
		if err := cleanPath(f.Path); err != nil {
			return err
		}
		if k := strings.ToLower(f.Path); seen[k] {
			return fmt.Errorf("%w: %s twice", errs.BadRequest, f.Path)
		} else {
			seen[k] = true
		}
		total += len(f.Data)
	}
	if total > maxBytes {
		return fmt.Errorf("%w: too big (at most %d MB)", errs.BadRequest, maxBytes>>20)
	}
	if !seen["skill.md"] {
		return fmt.Errorf("%w: a skill needs a SKILL.md", errs.BadRequest)
	}
	dir := m.skillsDir(agent)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || st.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return fmt.Errorf("%w: %s is a link; not writing through it", errs.Forbidden, dir)
	}
	target := filepath.Join(dir, name)
	old, err := os.Lstat(target)
	exists := err == nil
	if exists && !replace {
		return fmt.Errorf("%w: %s already has a skill named %s", errs.Conflict, agent, name)
	}
	if exists && (!old.IsDir() || old.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0) {
		return fmt.Errorf("%w: %s isn't a plain folder; replace it by hand", errs.Conflict, target)
	}
	tmp := filepath.Join(dir, ".tofu-new-"+strings.ToLower(rand.Text()[:8]))
	if err := writeTree(tmp, files); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if exists {
		bak := filepath.Join(m.BackupDir, "skills", agent, name+"-"+strconv.FormatInt(time.Now().Unix(), 10))
		if err := os.MkdirAll(filepath.Dir(bak), 0o755); err != nil {
			os.RemoveAll(tmp)
			return err
		}
		if err := os.Rename(target, bak); err != nil {
			os.RemoveAll(tmp)
			return fmt.Errorf("back up the old %s: %w", name, err)
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	return nil
}

func writeTree(root string, files []File) error {
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f.Path))
		if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("%w: invalid file path %q", errs.BadRequest, f.Path)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
