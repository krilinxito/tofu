package files

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// DefaultIgnore are folder names hidden from listings unless all=true.
var DefaultIgnore = map[string]bool{
	".git": true, "node_modules": true, ".venv": true, "dist": true, "target": true, "__pycache__": true,
}

type Entry struct {
	Name   string `json:"name"`
	Path   string `json:"path"` // relative to the project, '/'-separated
	Type   string `json:"type"` // "dir" | "file"
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Secret bool   `json:"secret,omitempty"`
}

// List returns one level of a folder: folders first, then files, by name.
// Credential files and symlinks that leave the project are left out.
func List(root, rel string, all bool) ([]Entry, error) {
	dir, err := Resolve(root, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%w: not a folder", errs.BadRequest)
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	base := cleanRel(rel)
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		if !all && DefaultIgnore[de.Name()] {
			continue
		}
		childRel := de.Name()
		if base != "" {
			childRel = base + "/" + de.Name()
		}
		real, err := Resolve(root, childRel) // follows and checks symlinks
		if err != nil {
			continue
		}
		info, err := os.Stat(real)
		if err != nil {
			continue
		}
		e := Entry{Name: de.Name(), Path: childRel, Type: "file", Size: info.Size(), Mtime: info.ModTime().Unix()}
		if info.IsDir() {
			e.Type, e.Size = "dir", 0
		} else {
			e.Secret = IsSecret(real)
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Type == "dir") != (out[j].Type == "dir") {
			return out[i].Type == "dir"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func cleanRel(rel string) string {
	var parts []string
	for _, seg := range strings.Split(strings.ReplaceAll(rel, `\`, "/"), "/") {
		if seg != "" && seg != "." {
			parts = append(parts, seg)
		}
	}
	return strings.Join(parts, "/")
}

// Servable reports why a file can't be served, nil if it can.
func Servable(root, rel string) error {
	p, err := Resolve(root, rel)
	if err != nil {
		return err
	}
	st, err := os.Stat(p)
	switch {
	case err != nil:
		return err
	case st.IsDir():
		return fmt.Errorf("%w: is a folder", errs.BadRequest)
	case IsSecret(p):
		return fmt.Errorf("%w: secret file: its values are shown one by one", errs.Forbidden)
	}
	return nil
}

// Serve writes a file's bytes with Range, ETag and Last-Modified support.
func Serve(w http.ResponseWriter, r *http.Request, root, rel string) error {
	if err := Servable(root, rel); err != nil {
		return err
	}
	p, err := Resolve(root, rel)
	if err != nil {
		return err
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	var body io.ReadSeeker = f
	etag := fmt.Sprintf(`"%x-%x"`, st.ModTime().UnixNano(), st.Size())
	if st.Size() <= MaxEdit {
		// What can be edited is identified by its content, and sent from the
		// same read, so the two always belong together.
		b, err := io.ReadAll(io.LimitReader(f, MaxEdit+1))
		if err != nil {
			return err
		}
		body, etag = bytes.NewReader(b), ETag(b)
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	// Project files are untrusted content, and a link (ADR 0010) can be opened
	// as a page: the sandbox keeps its scripts from running as Tofu.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	how := "inline"
	if r.URL.Query().Get("download") == "1" {
		how = "attachment"
	}
	w.Header().Set("Content-Disposition", how+"; filename*=UTF-8''"+urlEscape(filepath.Base(p)))
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), body)
	return nil
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// SearchPaths walks a project folder and returns up to limit '/'-separated
// relative file paths matching query (case-insensitive substring), skipping
// ignored build/VCS folders, hidden dot-directories, secrets, and symlinks
// leaving the project root (AGENTS.md rule 5).
func SearchPaths(root, query string, limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	dir, err := Resolve(root, "")
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	const maxWalk = 8000
	walked := 0
	type hit struct {
		path  string
		score int // lower is better: 0 = base prefix, 1 = base contains, 2 = path contains
	}
	var hits []hit
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if p == dir {
			return nil
		}
		name := d.Name()
		// Never follow symlinks or Windows NTFS junctions (ModeIrregular) outside the project root.
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if DefaultIgnore[name] || name == ".tofu" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		walked++
		if walked > maxWalk {
			return fs.SkipAll
		}
		// Skip hidden and secret files.
		if strings.HasPrefix(name, ".") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if IsSecret(p) {
			return nil
		}
		lowPath := strings.ToLower(relSlash)
		lowBase := strings.ToLower(name)
		if q != "" && !strings.Contains(lowPath, q) {
			return nil
		}
		score := 2
		if q == "" {
			score = 0
		} else if strings.HasPrefix(lowBase, q) {
			score = 0
		} else if strings.Contains(lowBase, q) {
			score = 1
		}
		hits = append(hits, hit{path: relSlash, score: score})
		return nil
	})
	if err != nil && err != fs.SkipAll {
		return nil, err
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		if len(hits[i].path) != len(hits[j].path) {
			return len(hits[i].path) < len(hits[j].path)
		}
		return hits[i].path < hits[j].path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.path
	}
	return out, nil
}
