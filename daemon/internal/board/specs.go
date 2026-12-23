package board

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const specsDirName = "specs"

var specSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

// Spec is a compact Spec-Driven Development contract stored in
// <project>/.tofu/specs/<slug>.md so orchestrators, workers, and verifiers
// share one crisp source of truth on disk (ADR 0033).
type Spec struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Status  string `json:"status"` // draft | approved | done
	Updated string `json:"updated,omitempty"`
	Body    string `json:"body"`
}

func checkSpecSlug(slug string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(slug))
	s = strings.TrimSuffix(s, ".md")
	if !specSlugRe.MatchString(s) {
		return "", fmt.Errorf("%w: spec slug %q must be lowercase letters, digits, and hyphens (1-48 chars)", errs.BadRequest, slug)
	}
	return s, nil
}

func normalizeSpecStatus(st string) string {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "approved", "active":
		return "approved"
	case "done", "completed":
		return "done"
	default:
		return "draft"
	}
}

func specDirSafe(root string, create bool) (string, error) {
	tofuDir := filepath.Join(root, ".tofu")
	dir := filepath.Join(tofuDir, specsDirName)
	for _, p := range []string{tofuDir, dir} {
		if st, err := os.Lstat(p); err == nil {
			if st.Mode()&fs.ModeSymlink != 0 {
				return "", fmt.Errorf("%w: refusing symlink %s", errs.Forbidden, p)
			}
			if !st.IsDir() {
				return "", fmt.Errorf("%w: %s is not a directory", errs.BadRequest, p)
			}
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if create {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func specFilePath(root, slug string, create bool) (string, string, error) {
	clean, err := checkSpecSlug(slug)
	if err != nil {
		return "", "", err
	}
	dir, err := specDirSafe(root, create)
	if err != nil {
		return "", "", err
	}
	p := filepath.Join(dir, clean+".md")
	if st, err := os.Lstat(p); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return "", "", fmt.Errorf("%w: refusing symlink spec %s", errs.Forbidden, clean)
	}
	return clean, p, nil
}

func parseSpecMarkdown(slug string, raw []byte) Spec {
	s := Spec{Slug: slug, Status: "draft"}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---\n"); end >= 0 {
			fm := text[4 : 4+end]
			s.Body = strings.TrimSpace(text[4+end+5:])
			for _, line := range strings.Split(fm, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "title":
					s.Title = v
				case "status":
					s.Status = normalizeSpecStatus(v)
				case "updated":
					s.Updated = v
				}
			}
		} else {
			s.Body = strings.TrimSpace(text)
		}
	} else {
		s.Body = strings.TrimSpace(text)
	}
	if s.Title == "" {
		s.Title = slug
	}
	return s
}

func formatSpecMarkdown(s Spec) []byte {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", strings.ReplaceAll(s.Title, "\n", " "))
	fmt.Fprintf(&b, "status: %s\n", normalizeSpecStatus(s.Status))
	if s.Updated != "" {
		fmt.Fprintf(&b, "updated: %s\n", s.Updated)
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(s.Body))
	b.WriteByte('\n')
	return []byte(b.String())
}

// ListSpecs returns all .tofu/specs/*.md files sorted newest-updated first.
func ListSpecs(root string) ([]Spec, error) {
	dir, err := specDirSafe(root, false)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Spec{}, nil
		}
		return nil, err
	}
	out := []Spec{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		slug, err := checkSpecSlug(e.Name())
		if err != nil {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if st, err := os.Lstat(p); err != nil || st.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		out = append(out, parseSpecMarkdown(slug, b))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Updated != out[j].Updated {
			return out[i].Updated > out[j].Updated
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

// GetSpec reads a single spec by slug.
func GetSpec(root, slug string) (Spec, error) {
	clean, p, err := specFilePath(root, slug, false)
	if err != nil {
		return Spec{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Spec{}, fmt.Errorf("%w: no spec %s", errs.NotFound, clean)
		}
		return Spec{}, err
	}
	return parseSpecMarkdown(clean, b), nil
}

// SaveSpec writes or updates <project>/.tofu/specs/<slug>.md cleanly.
func SaveSpec(root string, s Spec) (Spec, error) {
	clean, p, err := specFilePath(root, s.Slug, true)
	if err != nil {
		return Spec{}, err
	}
	s.Slug = clean
	s.Title = strings.TrimSpace(s.Title)
	if s.Title == "" {
		s.Title = clean
	}
	s.Status = normalizeSpecStatus(s.Status)
	s.Body = strings.TrimSpace(s.Body)
	if s.Body == "" {
		return Spec{}, fmt.Errorf("%w: spec body is required", errs.BadRequest)
	}
	if len(s.Body) > 32000 {
		return Spec{}, fmt.Errorf("%w: spec body too large (keep specs crisp, max 32 KB)", errs.BadRequest)
	}
	s.Updated = time.Now().UTC().Format("2006-01-02T15:04Z")
	if err := os.WriteFile(p, formatSpecMarkdown(s), 0o644); err != nil {
		return Spec{}, err
	}
	return s, nil
}

// DeleteSpec removes a spec file by slug.
func DeleteSpec(root, slug string) error {
	clean, p, err := specFilePath(root, slug, false)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: no spec %s", errs.NotFound, clean)
		}
		return err
	}
	return nil
}
