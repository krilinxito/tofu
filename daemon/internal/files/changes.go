package files

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// maxSnapEntries bounds a non-git directory walk so huge folders stay fast.
const maxSnapEntries = 20_000

// FileChange is one added, modified, deleted or renamed path inside a project.
type FileChange struct {
	Path   string `json:"path"`           // relative to project root, '/'-separated
	Status string `json:"status"`         // "added" | "modified" | "deleted" | "renamed"
	Kind   string `json:"kind,omitempty"` // "file" | "dir"
	Size   int64  `json:"size,omitempty"`
	Mtime  int64  `json:"mtime,omitempty"`
	From   string `json:"from,omitempty"` // original path when renamed
}

// ChangesReport lists current project structure changes, from git when the
// project is a repository or from a baseline snapshot otherwise.
type ChangesReport struct {
	Source  string       `json:"source"`          // "git" | "snapshot"
	Since   int64        `json:"since,omitempty"` // unix seconds when baseline was taken
	Changes []FileChange `json:"changes"`
	Capped  bool         `json:"capped,omitempty"`
}

type snapEntry struct {
	isDir bool
	size  int64
	mtime int64
}

// Snapshot is a lightweight, observe-only point-in-time map of files inside a
// project root, used to track disk changes without git (ADR 0028).
type Snapshot struct {
	entries map[string]snapEntry
	capped  bool
	since   int64
}

// Empty reports whether s has never been taken.
func (s Snapshot) Empty() bool { return s.entries == nil }

// TakeSnapshot walks root (respecting DefaultIgnore and .tofu/ internals) and
// captures file sizes and mtimes.
func TakeSnapshot(root string) Snapshot {
	entries, capped := walkSnapshot(root)
	return Snapshot{entries: entries, capped: capped, since: time.Now().Unix()}
}

// DiffSnapshot returns sorted file/folder changes between two snapshots.
func DiffSnapshot(base, curr Snapshot) []FileChange {
	return diffSnapshots(base.entries, curr.entries)
}

type baseline struct {
	root    string
	since   int64
	entries map[string]snapEntry
	capped  bool
}

// ChangeTracker tracks folder and file changes per project. For git repos it
// reads `git status`; for non-git projects it diffs against an in-memory
// baseline snapshot taken when a session starts or when Files is first opened.
type ChangeTracker struct {
	mu    sync.Mutex
	bases map[string]baseline
}

func (t *ChangeTracker) EnsureBaseline(projectID, root string) {
	if projectID == "" || root == "" || isGitRepo(root) {
		return
	}
	t.mu.Lock()
	if b, ok := t.bases[projectID]; ok && b.root == root {
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()

	entries, capped := walkSnapshot(root)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bases == nil {
		t.bases = map[string]baseline{}
	}
	if b, ok := t.bases[projectID]; !ok || b.root != root {
		t.bases[projectID] = baseline{root: root, since: time.Now().Unix(), entries: entries, capped: capped}
	}
}

// Reset takes a fresh snapshot baseline for a non-git project and returns the
// resulting report.
func (t *ChangeTracker) Reset(ctx context.Context, projectID, root string) (ChangesReport, error) {
	if isGitRepo(root) {
		return t.Changes(ctx, projectID, root)
	}
	entries, capped := walkSnapshot(root)
	now := time.Now().Unix()
	t.mu.Lock()
	if t.bases == nil {
		t.bases = map[string]baseline{}
	}
	t.bases[projectID] = baseline{root: root, since: now, entries: entries, capped: capped}
	t.mu.Unlock()
	return ChangesReport{Source: "snapshot", Since: now, Changes: []FileChange{}, Capped: capped}, nil
}

// Changes reports current file and folder changes inside root.
func (t *ChangeTracker) Changes(ctx context.Context, projectID, root string) (ChangesReport, error) {
	if isGitRepo(root) {
		if rep, ok := gitChanges(ctx, root); ok {
			return rep, nil
		}
	}
	nowEntries, capped := walkSnapshot(root)
	t.mu.Lock()
	if t.bases == nil {
		t.bases = map[string]baseline{}
	}
	b, ok := t.bases[projectID]
	if !ok || b.root != root {
		b = baseline{root: root, since: time.Now().Unix(), entries: nowEntries, capped: capped}
		t.bases[projectID] = b
		t.mu.Unlock()
		return ChangesReport{Source: "snapshot", Since: b.since, Changes: []FileChange{}, Capped: capped}, nil
	}
	t.mu.Unlock()

	changes := diffSnapshots(b.entries, nowEntries)
	return ChangesReport{
		Source:  "snapshot",
		Since:   b.since,
		Changes: changes,
		Capped:  capped || b.capped,
	}, nil
}

func isGitRepo(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

func gitChanges(ctx context.Context, root string) (ChangesReport, bool) {
	gctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(gctx, "git", "-C", root, "status", "--porcelain=v1", "-uall", "-z")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "MSYS_NO_PATHCONV=1")
	out, err := cmd.Output()
	if err != nil {
		return ChangesReport{}, false
	}
	changes := parseGitPorcelainZ(root, out)
	return ChangesReport{Source: "git", Changes: changes}, true
}

func parseGitPorcelainZ(root string, raw []byte) []FileChange {
	parts := bytes.Split(raw, []byte{0})
	out := make([]FileChange, 0)
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) < 4 {
			continue
		}
		x, y := rec[0], rec[1]
		rel := cleanRel(string(rec[3:]))
		var from string
		if x == 'R' || y == 'R' || x == 'C' || y == 'C' {
			if i+1 < len(parts) {
				i++
				from = cleanRel(string(parts[i]))
			}
		}
		if rel == "" || skipTrackedPath(rel) {
			continue
		}
		status := gitStatusCode(x, y)
		fc := FileChange{Path: rel, Status: status, From: from}
		if status != "deleted" {
			if abs, err := Resolve(root, rel); err == nil {
				if st, err := os.Stat(abs); err == nil {
					if st.IsDir() {
						fc.Kind = "dir"
					} else {
						fc.Kind, fc.Size, fc.Mtime = "file", st.Size(), st.ModTime().Unix()
					}
				}
			}
		}
		if fc.Kind == "" {
			fc.Kind = "file"
		}
		out = append(out, fc)
	}
	sortChanges(out)
	return out
}

func gitStatusCode(x, y byte) string {
	switch {
	case x == '?' && y == '?':
		return "added"
	case x == 'D' || y == 'D':
		return "deleted"
	case x == 'R' || y == 'R':
		return "renamed"
	case x == 'A' || y == 'A':
		return "added"
	default:
		return "modified"
	}
}

func skipTrackedPath(rel string) bool {
	if rel == ".tofu/attachments" || strings.HasPrefix(rel, ".tofu/attachments/") {
		return true
	}
	if rel == ".tofu/worktrees" || strings.HasPrefix(rel, ".tofu/worktrees/") {
		return true
	}
	return false
}

func walkSnapshot(root string) (map[string]snapEntry, bool) {
	entries := map[string]snapEntry{}
	capped := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == root {
			return nil
		}
		relPath, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel := cleanRel(relPath)
		if rel == "" {
			return nil
		}
		name := d.Name()
		if d.IsDir() && (DefaultIgnore[name] || skipTrackedPath(rel)) {
			return filepath.SkipDir
		}
		if skipTrackedPath(rel) {
			return nil
		}
		// Never follow symlinks or Windows NTFS junctions (ModeIrregular) outside the project root.
		if d.Type()&(os.ModeSymlink|fs.ModeIrregular) != 0 {
			if _, err := Resolve(root, rel); err != nil {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if len(entries) >= maxSnapEntries {
			capped = true
			return fs.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.IsDir() {
			entries[rel] = snapEntry{isDir: true, mtime: info.ModTime().Unix()}
		} else {
			entries[rel] = snapEntry{isDir: false, size: info.Size(), mtime: info.ModTime().UnixNano()}
		}
		return nil
	})
	return entries, capped
}

func diffSnapshots(base, curr map[string]snapEntry) []FileChange {
	out := make([]FileChange, 0)
	for p, c := range curr {
		b, existed := base[p]
		if !existed {
			kind := "file"
			mtime := c.mtime / int64(time.Second)
			if c.isDir {
				kind, mtime = "dir", c.mtime
			}
			out = append(out, FileChange{Path: p, Status: "added", Kind: kind, Size: c.size, Mtime: mtime})
			continue
		}
		if !c.isDir && !b.isDir && (c.size != b.size || c.mtime != b.mtime) {
			out = append(out, FileChange{Path: p, Status: "modified", Kind: "file", Size: c.size, Mtime: c.mtime / int64(time.Second)})
		} else if c.isDir != b.isDir {
			kind := "file"
			if c.isDir {
				kind = "dir"
			}
			out = append(out, FileChange{Path: p, Status: "modified", Kind: kind, Size: c.size})
		}
	}
	for p, b := range base {
		if _, exists := curr[p]; !exists {
			kind := "file"
			if b.isDir {
				kind = "dir"
			}
			out = append(out, FileChange{Path: p, Status: "deleted", Kind: kind})
		}
	}
	sortChanges(out)
	return out
}

func sortChanges(xs []FileChange) {
	sort.Slice(xs, func(i, j int) bool {
		return strings.ToLower(xs[i].Path) < strings.ToLower(xs[j].Path)
	})
}
