package board

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const rolesDirName = "roles"

var roleSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)

// RoleFile is a versionable lightweight role definition stored in
// <project>/.tofu/roles/<slug>.md with YAML frontmatter (ADR 0036).
type RoleFile struct {
	Slug        string               `json:"slug"`
	Kind        string               `json:"kind,omitempty"`
	Model       string               `json:"model,omitempty"`
	Effort      string               `json:"effort,omitempty"`
	Mode        string               `json:"mode,omitempty"`
	Owns        string               `json:"owns,omitempty"`
	Skills      []string             `json:"skills,omitempty"`
	Worktree    bool                 `json:"worktree,omitempty"`
	Fresh       bool                 `json:"fresh,omitempty"`
	NativeAgent bool                 `json:"native_agent,omitempty"`
	Fallback    []store.RoleFallback `json:"fallback,omitempty"`
	Note        string               `json:"note,omitempty"`
	Body        string               `json:"body"`
}

func checkRoleSlug(slug string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(slug))
	s = strings.TrimSuffix(s, ".md")
	if !roleSlugRe.MatchString(s) {
		return "", fmt.Errorf("%w: role slug %q must be lowercase letters, digits, and hyphens (1-24 chars)", errs.BadRequest, slug)
	}
	return s, nil
}

func projectSubdirSafe(root string, create bool, parts ...string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	cur := root
	for _, seg := range parts {
		cur = filepath.Join(cur, seg)
		if st, err := os.Lstat(cur); err == nil {
			if isLinkOrIrregular(st.Mode()) {
				return "", fmt.Errorf("%w: refusing symlink or junction %s", errs.Forbidden, cur)
			}
			if !st.IsDir() {
				return "", fmt.Errorf("%w: %s is not a directory", errs.BadRequest, cur)
			}
			realP, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			rel, err := filepath.Rel(realRoot, realP)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("%w: refusing path outside project root %s", errs.Forbidden, cur)
			}
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if create {
		if err := os.MkdirAll(cur, 0o755); err != nil {
			return "", err
		}
	}
	return cur, nil
}

func roleFilePath(root, slug string, create bool) (string, string, error) {
	clean, err := checkRoleSlug(slug)
	if err != nil {
		return "", "", err
	}
	dir, err := projectSubdirSafe(root, create, ".tofu", rolesDirName)
	if err != nil {
		return "", "", err
	}
	p := filepath.Join(dir, clean+".md")
	if st, err := os.Lstat(p); err == nil && isLinkOrIrregular(st.Mode()) {
		return "", "", fmt.Errorf("%w: refusing symlink role %s", errs.Forbidden, clean)
	}
	return clean, p, nil
}

func cleanSkills(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimPrefix(strings.TrimSpace(s), "/")
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func parseRoleMarkdown(slug string, raw []byte) RoleFile {
	r := RoleFile{Slug: slug}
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
				v = strings.TrimSpace(v)
				unquoted := strings.Trim(v, `"'`)
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "kind":
					r.Kind = unquoted
				case "model":
					r.Model = unquoted
				case "effort":
					r.Effort = unquoted
				case "mode":
					r.Mode = unquoted
				case "owns":
					r.Owns = unquoted
				case "note":
					r.Note = unquoted
				case "worktree":
					r.Worktree, _ = strconv.ParseBool(unquoted)
				case "fresh":
					r.Fresh, _ = strconv.ParseBool(unquoted)
				case "native_agent":
					r.NativeAgent, _ = strconv.ParseBool(unquoted)
				case "skills":
					if strings.HasPrefix(v, "[") {
						var arr []string
						if json.Unmarshal([]byte(v), &arr) == nil {
							r.Skills = cleanSkills(arr)
							continue
						}
						v = strings.Trim(v, "[]")
					}
					if v != "" {
						var parts []string
						for _, part := range strings.Split(v, ",") {
							parts = append(parts, strings.Trim(strings.TrimSpace(part), `"'`))
						}
						r.Skills = cleanSkills(parts)
					}
				case "fallback":
					var fb []store.RoleFallback
					if json.Unmarshal([]byte(v), &fb) == nil && len(fb) > 0 {
						r.Fallback = fb
					}
				}
			}
			r.Body = strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
			return r
		}
	}
	r.Body = strings.TrimSpace(text)
	return r
}

func formatRoleMarkdown(r RoleFile) []byte {
	cleanLine := strings.NewReplacer("\r", "", "\n", " ")
	var b strings.Builder
	b.WriteString("---\n")
	if r.Kind != "" {
		fmt.Fprintf(&b, "kind: %s\n", cleanLine.Replace(r.Kind))
	}
	if r.Model != "" {
		fmt.Fprintf(&b, "model: %s\n", cleanLine.Replace(r.Model))
	}
	if r.Effort != "" {
		fmt.Fprintf(&b, "effort: %s\n", cleanLine.Replace(r.Effort))
	}
	if r.Mode != "" {
		fmt.Fprintf(&b, "mode: %s\n", cleanLine.Replace(r.Mode))
	}
	if r.Owns != "" {
		fmt.Fprintf(&b, "owns: %s\n", cleanLine.Replace(r.Owns))
	}
	if sk := cleanSkills(r.Skills); len(sk) > 0 {
		raw, _ := json.Marshal(sk)
		fmt.Fprintf(&b, "skills: %s\n", string(raw))
	}
	if r.Worktree {
		b.WriteString("worktree: true\n")
	}
	if r.Fresh {
		b.WriteString("fresh: true\n")
	}
	if r.NativeAgent {
		b.WriteString("native_agent: true\n")
	}
	if r.Note != "" {
		fmt.Fprintf(&b, "note: %s\n", cleanLine.Replace(r.Note))
	}
	if len(r.Fallback) > 0 {
		raw, _ := json.Marshal(r.Fallback)
		fmt.Fprintf(&b, "fallback: %s\n", string(raw))
	}
	b.WriteString("---\n")
	if body := strings.TrimSpace(strings.ReplaceAll(r.Body, "\r\n", "\n")); body != "" {
		b.WriteByte('\n')
		b.WriteString(body)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// ListRoles returns all <project>/.tofu/roles/*.md definitions sorted by slug.
func ListRoles(root string) ([]RoleFile, error) {
	dir, err := projectSubdirSafe(root, false, ".tofu", rolesDirName)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []RoleFile{}, nil
		}
		return nil, err
	}
	out := []RoleFile{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		slug, err := checkRoleSlug(e.Name())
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
		out = append(out, parseRoleMarkdown(slug, b))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// GetRole reads one role file from <project>/.tofu/roles/<slug>.md.
func GetRole(root, slug string) (RoleFile, error) {
	clean, p, err := roleFilePath(root, slug, false)
	if err != nil {
		return RoleFile{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RoleFile{}, fmt.Errorf("%w: no role %s", errs.NotFound, clean)
		}
		return RoleFile{}, err
	}
	return parseRoleMarkdown(clean, b), nil
}

// SaveRole writes <project>/.tofu/roles/<slug>.md atomically.
func SaveRole(root string, r RoleFile) (RoleFile, error) {
	clean, p, err := roleFilePath(root, r.Slug, true)
	if err != nil {
		return RoleFile{}, err
	}
	r.Slug = clean
	r.Skills = cleanSkills(r.Skills)
	r.Body = strings.TrimSpace(r.Body)
	if len(r.Body) > 16000 {
		return RoleFile{}, fmt.Errorf("%w: role instructions too large (max 16 KB)", errs.BadRequest)
	}
	if err := writeAtomicFile(p, formatRoleMarkdown(r)); err != nil {
		return RoleFile{}, err
	}
	return r, nil
}

// DeleteRole removes <project>/.tofu/roles/<slug>.md.
func DeleteRole(root, slug string) error {
	clean, p, err := roleFilePath(root, slug, false)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: no role %s", errs.NotFound, clean)
		}
		return err
	}
	return nil
}

// NativeAgentName is the CLI `--agent` name synced for a role inside a project.
func NativeAgentName(slug string) string { return "tofu-" + slug }

// SyncNativeAgent writes a project-local native agent file for roles opting
// into `--agent` mode (ADR 0036):
//   - claude   -> <root>/.claude/agents/tofu-<slug>.md
//   - agy      -> <root>/.agents/agents/tofu-<slug>.md
//   - opencode -> <root>/.opencode/agents/tofu-<slug>.md
//   - codex    -> "" (falls back cleanly to Universal .tofu/roles/<slug>.md)
//
// Never writes outside root and refuses symlinks/junctions.
func SyncNativeAgent(root string, r RoleFile) (string, error) {
	clean, err := checkRoleSlug(r.Slug)
	if err != nil {
		return "", err
	}
	var parts []string
	switch r.Kind {
	case "claude":
		parts = []string{".claude", "agents"}
	case "agy":
		parts = []string{".agents", "agents"}
	case "opencode":
		parts = []string{".opencode", "agents"}
	default:
		return "", nil
	}
	dir, err := projectSubdirSafe(root, true, parts...)
	if err != nil {
		return "", err
	}
	name := NativeAgentName(clean)
	p := filepath.Join(dir, name+".md")
	if st, err := os.Lstat(p); err == nil && isLinkOrIrregular(st.Mode()) {
		return "", fmt.Errorf("%w: refusing symlink native agent %s", errs.Forbidden, p)
	}

	desc := strings.TrimSpace(r.Note)
	if desc == "" {
		desc = fmt.Sprintf("Tofu %s role", clean)
	}
	desc = strings.NewReplacer("\r", "", "\n", " ").Replace(desc)

	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "description: %s\n", desc)
	if r.Kind == "opencode" {
		perm := "ask"
		if r.Mode == "bypass" || r.Mode == "auto" {
			perm = "allow"
		}
		fmt.Fprintf(&b, "permission: %s\n", perm)
	}
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "You are the **%s** role in a Tofu workspace.\n", clean)
	if r.Owns != "" {
		fmt.Fprintf(&b, "\nAssigned scope (`owns`): `%s`. Stay inside these paths unless your lead asks otherwise.\n", r.Owns)
	}
	if sk := cleanSkills(r.Skills); len(sk) > 0 {
		slash := make([]string, len(sk))
		for i, s := range sk {
			slash[i] = "/" + s
		}
		fmt.Fprintf(&b, "\nLinked skills: %s\n", strings.Join(slash, ", "))
	}
	if r.Worktree {
		b.WriteString("\nWorktree mode: commit changes on your branch with a clean working tree before finishing your turn.\n")
	}
	if body := strings.TrimSpace(r.Body); body != "" {
		b.WriteString("\n")
		b.WriteString(body)
		b.WriteByte('\n')
	}
	if err := writeAtomicFile(p, []byte(b.String())); err != nil {
		return "", err
	}
	return p, nil
}
