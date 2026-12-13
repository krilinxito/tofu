package files

import (
	"fmt"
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

// Serve writes a file's bytes with Range and Last-Modified support.
func Serve(w http.ResponseWriter, r *http.Request, root, rel string) error {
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
	if st.IsDir() {
		return fmt.Errorf("%w: is a folder", errs.BadRequest)
	}
	if IsSecret(p) {
		return fmt.Errorf("%w: secret file (masked viewing arrives in Phase 6)", errs.Forbidden)
	}
	// Project files are untrusted content. The endpoint needs a bearer
	// header, so browsers never navigate to it; the sandbox CSP is defence
	// in depth should a response ever be rendered as a document.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+urlEscape(filepath.Base(p)))
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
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
