package files

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// MaxImage is the largest image attachment Tofu accepts from a client.
const MaxImage = 15 << 20

// AttachDir holds images pasted or attached from the UI, inside the project
// root (AGENTS.md rule 5) and kept out of git via .git/info/exclude.
const AttachDir = ".tofu/attachments"

var imageExt = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// SaveImage validates and saves an uploaded image inside workDir (which must
// stay inside projectRoot) under .tofu/attachments/, returning its '/'-separated
// path relative to workDir.
func SaveImage(projectRoot, workDir string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("%w: empty image", errs.BadRequest)
	}
	if len(data) > MaxImage {
		return "", fmt.Errorf("%w: image is too large (15 MB max)", errs.BadRequest)
	}
	mime := http.DetectContentType(data)
	ext, ok := imageExt[mime]
	if !ok {
		return "", fmt.Errorf("%w: only PNG, JPEG, GIF and WebP images are supported", errs.BadRequest)
	}
	rootAbs, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)
	dir := rootAbs
	if workDir != "" {
		wAbs, err := filepath.Abs(workDir)
		if err != nil {
			return "", err
		}
		wAbs = filepath.Clean(wAbs)
		if !within(rootAbs, wAbs) {
			return "", fmt.Errorf("%w: working folder outside project", errs.Forbidden)
		}
		relWork, err := filepath.Rel(rootAbs, wAbs)
		if err != nil {
			return "", err
		}
		if relWork != "." {
			dir, err = Resolve(rootAbs, filepath.ToSlash(relWork))
			if err != nil {
				return "", err
			}
		}
	}

	// Ensure .tofu and .tofu/attachments stay inside projectRoot without following escaping symlinks.
	tofuDir, err := ensureSubdir(rootAbs, dir, ".tofu")
	if err != nil {
		return "", err
	}
	attDir, err := ensureSubdir(rootAbs, tofuDir, "attachments")
	if err != nil {
		return "", err
	}

	excludeAttachments(rootAbs)

	name := "img-" + strings.ToLower(rand.Text()[:16]) + ext
	full := filepath.Join(attDir, name)
	f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", denied(err)
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		os.Remove(full)
		return "", denied(err)
	}
	return AttachDir + "/" + name, nil
}

func ensureSubdir(projectRoot, parent, name string) (string, error) {
	p := filepath.Join(parent, name)
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(p, 0o755); err != nil {
			return "", denied(err)
		}
		return p, nil
	}
	if err != nil {
		return "", err
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		rel, err := filepath.Rel(projectRoot, p)
		if err != nil {
			return "", err
		}
		resolved, err := Resolve(projectRoot, filepath.ToSlash(rel))
		if err != nil {
			return "", err
		}
		st, err := os.Stat(resolved)
		if err != nil || !st.IsDir() {
			return "", fmt.Errorf("%w: %s is not a folder", errs.Forbidden, name)
		}
		return resolved, nil
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%w: %s is not a folder", errs.Conflict, name)
	}
	return p, nil
}

// excludeAttachments adds .tofu/attachments/ to .git/info/exclude when the
// project is a git repository, never touching .gitignore.
func excludeAttachments(projectRoot string) {
	infoDir := filepath.Join(projectRoot, ".git", "info")
	if st, err := os.Stat(infoDir); err != nil || !st.IsDir() {
		return
	}
	excl := filepath.Join(infoDir, "exclude")
	const rule = ".tofu/attachments/"
	if f, err := os.Open(excl); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if strings.TrimSpace(sc.Text()) == rule {
				f.Close()
				return
			}
		}
		f.Close()
	}
	f, err := os.OpenFile(excl, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 0 {
		_, _ = f.WriteString("\n")
	}
	_, _ = f.WriteString(rule + "\n")
}
