// Package files gives read access to files inside project roots
// (DESIGN §16). Every path goes through Resolve, which enforces §12 S5
// (stay inside the root) and S8 (never expose agent credentials).
package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Resolve turns a client path (relative to root, '/'-separated) into an
// absolute path that is guaranteed to be inside root after following
// symlinks. "" and "." mean the root itself.
func Resolve(root, rel string) (string, error) {
	if strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("%w: invalid path", errs.BadRequest)
	}
	clientPath := strings.ReplaceAll(rel, `\`, "/")
	if strings.HasPrefix(clientPath, "/") || filepath.VolumeName(filepath.FromSlash(clientPath)) != "" || strings.Contains(clientPath, ":") {
		return "", fmt.Errorf("%w: path must be relative to the project", errs.BadRequest)
	}
	var parts []string
	for _, seg := range strings.Split(clientPath, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", fmt.Errorf("%w: '..' is not allowed", errs.BadRequest)
		}
		parts = append(parts, seg)
	}
	real, err := walk(root, parts)
	if err != nil {
		return "", err
	}
	if IsCredential(real) {
		return "", fmt.Errorf("%w: agent credential files are never served", errs.Forbidden)
	}
	return real, nil
}

const maxHops = 40

// walk resolves parts below root one component at a time. Every symlink and
// junction (a reparse point Go reports as ModeIrregular) is followed by hand
// with os.Readlink, and the walk restarts from root so that every hop is
// checked. It deliberately avoids filepath.EvalSymlinks, whose handling of
// Windows junctions changed in Go 1.23 and depends on GODEBUG.
func walk(root string, parts []string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	root = filepath.Clean(root)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", fmt.Errorf("project root unavailable: %s", root)
	}
	cur := root
	for hops := 0; len(parts) > 0; {
		next := filepath.Join(cur, parts[0])
		fi, err := os.Lstat(next)
		if err != nil {
			return "", fmt.Errorf("%w: %s", errs.NotFound, strings.Join(parts, "/"))
		}
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
			cur, parts = next, parts[1:]
			continue
		}
		if hops++; hops > maxHops {
			return "", fmt.Errorf("%w: too many links", errs.Forbidden)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", fmt.Errorf("%w: unreadable link", errs.Forbidden)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(cur, target)
		}
		target = filepath.Clean(target)
		if !within(root, target) {
			return "", fmt.Errorf("%w: path leaves the project", errs.Forbidden)
		}
		// Restart from root with the link's target plus what remains.
		rel, _ := filepath.Rel(root, target)
		var restart []string
		if rel != "." {
			restart = strings.Split(rel, string(filepath.Separator))
		}
		cur, parts = root, append(restart, parts[1:]...)
	}
	return cur, nil
}

// within reports whether p is root or inside it. filepath.Rel compares
// case-insensitively on Windows.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// IsCredential matches agent and tool credential files (S8). They are
// hidden from listings and refused, even when a project contains them.
func IsCredential(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	dirs := strings.Split(strings.ToLower(filepath.ToSlash(filepath.Dir(p))), "/")
	in := func(name string) bool {
		for _, d := range dirs {
			if d == name {
				return true
			}
		}
		return false
	}
	switch {
	case in(".claude") && strings.HasPrefix(base, ".credentials"):
		return true
	case in(".gemini") && (strings.Contains(base, "oauth") || strings.Contains(base, "credential") || strings.Contains(base, "token")):
		return true
	case base == ".git-credentials" || base == ".netrc" || base == "_netrc":
		return true
	}
	return false
}

// IsSecret matches files whose values must be masked (S6). Until Phase 6
// they are listed but not served.
func IsSecret(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	if strings.HasPrefix(base, ".env") {
		return true
	}
	if ext := filepath.Ext(base); ext == ".pem" || ext == ".key" || ext == ".p12" || ext == ".pfx" {
		return true
	}
	for _, k := range []string{"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa"} {
		if strings.HasPrefix(base, k) && !strings.HasSuffix(base, ".pub") {
			return true
		}
	}
	return false
}
