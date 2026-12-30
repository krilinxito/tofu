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

func isLinkOrIrregular(m fs.FileMode) bool {
	return m&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

func specDirSafe(root string, create bool) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	tofuDir := filepath.Join(root, ".tofu")
	dir := filepath.Join(tofuDir, specsDirName)
	for _, p := range []string{tofuDir, dir} {
		if st, err := os.Lstat(p); err == nil {
			if isLinkOrIrregular(st.Mode()) {
				return "", fmt.Errorf("%w: refusing symlink or junction %s", errs.Forbidden, p)
			}
			if !st.IsDir() {
				return "", fmt.Errorf("%w: %s is not a directory", errs.BadRequest, p)
			}
			realP, err := filepath.EvalSymlinks(p)
			if err != nil {
				return "", err
			}
			rel, err := filepath.Rel(realRoot, realP)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("%w: refusing path outside project root %s", errs.Forbidden, p)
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
	if st, err := os.Lstat(p); err == nil && isLinkOrIrregular(st.Mode()) {
		return "", "", fmt.Errorf("%w: refusing symlink spec %s", errs.Forbidden, clean)
	}
	return clean, p, nil
}

func parseSpecMarkdown(slug string, raw []byte) Spec {
	s := Spec{Slug: slug, Status: "draft"}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		end := -1
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				end = i
				break
			}
		}
		if end > 0 {
			for _, line := range lines[1:end] {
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
			s.Body = strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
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
	cleanTitle := strings.NewReplacer("\r", "", "\n", " ").Replace(s.Title)
	fmt.Fprintf(&b, "title: %s\n", cleanTitle)
	fmt.Fprintf(&b, "status: %s\n", normalizeSpecStatus(s.Status))
	if s.Updated != "" {
		fmt.Fprintf(&b, "updated: %s\n", s.Updated)
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(strings.ReplaceAll(s.Body, "\r\n", "\n")))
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
		if st, err := os.Lstat(p); err != nil || isLinkOrIrregular(st.Mode()) {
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

// UpdateSpec is SaveSpec for an agent: what it leaves out (title, status,
// body) stays as it was, so `--status done` alone closes a spec. The header
// that reading a spec prints, or the file's own, is not part of the body.
func UpdateSpec(root string, s Spec) (Spec, error) {
	var head Spec
	s.Body, head = splitSpecHeader(s.Body)
	old, err := GetSpec(root, s.Slug)
	if err != nil && !errors.Is(err, errs.NotFound) {
		return Spec{}, err
	}
	first := func(vals ...string) string {
		for _, v := range vals {
			if strings.TrimSpace(v) != "" {
				return v
			}
		}
		return ""
	}
	s.Title = first(s.Title, head.Title, old.Title)
	s.Status = first(s.Status, head.Status, old.Status)
	s.Body = first(s.Body, old.Body)
	return SaveSpec(root, s)
}

// The line `tofu spec get` and spec_read print above a spec.
var specPrintedRe = regexp.MustCompile(`^# (.*) \[[a-z0-9-]+\] \((draft|approved|done)\)(?:\n|$)`)

func splitSpecHeader(body string) (string, Spec) {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if m := specPrintedRe.FindStringSubmatch(body); m != nil {
		return strings.TrimSpace(body[len(m[0]):]), Spec{Title: m[1], Status: m[2]}
	}
	if head, _, ok := strings.Cut(strings.TrimPrefix(body, "---\n"), "\n---"); ok && strings.HasPrefix(body, "---\n") && strings.Contains("\n"+head, "\nstatus:") {
		f := parseSpecMarkdown("", []byte(body))
		return f.Body, f
	}
	return body, Spec{}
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
	if err := writeAtomicFile(p, formatSpecMarkdown(s)); err != nil {
		return Spec{}, err
	}
	return s, nil
}

func writeAtomicFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".spec-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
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
