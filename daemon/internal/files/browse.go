package files

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// The folder picker (ADR 0006): the one exception to "paths stay inside a
// project root". It lists folder NAMES only (never files, sizes or contents)
// inside the user's home folder, so a project can be chosen or created from
// the UI. Hidden folders (dot-names, Windows hidden/system) and AppData are
// skipped and can't be entered, which keeps agent login folders out of view.

type Dir struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to home, '/'-separated
	Abs  string `json:"abs"`  // native absolute path, for POST /projects
	Git  bool   `json:"git"`  // has a .git folder
}

type Listing struct {
	Home   string `json:"home"`
	Path   string `json:"path"`
	Abs    string `json:"abs"`
	Parent string `json:"parent"` // "" at the top
	Top    bool   `json:"top"`
	Dirs   []Dir  `json:"dirs"`
}

// Dirs lists the visible sub-folders of home/rel.
func Dirs(home, rel string) (Listing, error) {
	rel = cleanRel(rel)
	for _, seg := range strings.Split(rel, "/") {
		if seg != "" && skipName(seg) {
			return Listing{}, fmt.Errorf("%w: hidden folder", errs.Forbidden)
		}
	}
	abs, err := Resolve(home, rel)
	if err != nil {
		return Listing{}, err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return Listing{}, fmt.Errorf("%w: not a folder", errs.BadRequest)
	}
	des, err := os.ReadDir(abs)
	if err != nil {
		return Listing{}, fmt.Errorf("%w: %v", errs.Forbidden, err)
	}
	out := Listing{Home: filepath.Clean(home), Path: rel, Abs: abs, Top: rel == "", Dirs: []Dir{}}
	if rel != "" {
		out.Parent = strings.TrimPrefix(path.Dir("/"+rel), "/")
	}
	for _, de := range des {
		name := de.Name()
		if skipName(name) {
			continue
		}
		childRel := path.Join(rel, name)
		child, err := Resolve(home, childRel) // follows links, refuses escapes
		if err != nil {
			continue
		}
		st, err := os.Stat(child)
		if err != nil || !st.IsDir() || hidden(filepath.Join(abs, name)) {
			continue
		}
		_, gitErr := os.Stat(filepath.Join(child, ".git"))
		out.Dirs = append(out.Dirs, Dir{Name: name, Path: childRel, Abs: filepath.Join(abs, name), Git: gitErr == nil})
	}
	sort.Slice(out.Dirs, func(i, j int) bool { return strings.ToLower(out.Dirs[i].Name) < strings.ToLower(out.Dirs[j].Name) })
	return out, nil
}

func skipName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.EqualFold(name, "AppData") || DefaultIgnore[name]
}

// ResolveAbs is Resolve for a native absolute path that must lie inside root.
func ResolveAbs(root, abs string) (string, error) {
	if abs == "" || !filepath.IsAbs(abs) {
		return "", fmt.Errorf("%w: an absolute folder path is required", errs.BadRequest)
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(abs))
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: folder must be inside %s", errs.Forbidden, root)
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg != "." && seg != "" && skipName(seg) {
			return "", fmt.Errorf("%w: hidden folder", errs.Forbidden)
		}
	}
	return Resolve(root, filepath.ToSlash(rel))
}
