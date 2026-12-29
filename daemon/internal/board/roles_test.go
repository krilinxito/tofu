package board

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestRolesCRUDAndSlugGuard(t *testing.T) {
	root := t.TempDir()

	saved, err := SaveRole(root, RoleFile{
		Slug:        "coder",
		Kind:        "agy",
		Model:       "gemini-4-neon-medium",
		Mode:        "bypass",
		Owns:        "game/, shaders/",
		Skills:      []string{"/anti-slop", "godot-shaders", "anti-slop"},
		Worktree:    true,
		Fresh:       true,
		NativeAgent: true,
		Note:        "Implements gameplay features",
		Fallback:    []store.RoleFallback{{Kind: "claude", Model: "sonnet"}},
		Body:        "Keep frame times under 8ms.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(saved.Skills, []string{"anti-slop", "godot-shaders"}) {
		t.Fatalf("skills = %v", saved.Skills)
	}

	got, err := GetRole(root, "coder")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "agy" || got.Mode != "bypass" || !got.Worktree || !got.Fresh || !got.NativeAgent || got.Owns != "game/, shaders/" {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
	if got.Body != "Keep frame times under 8ms." || len(got.Fallback) != 1 || got.Fallback[0].Kind != "claude" {
		t.Fatalf("body/fallback mismatch: %+v", got)
	}

	list, err := ListRoles(root)
	if err != nil || len(list) != 1 || list[0].Slug != "coder" {
		t.Fatalf("ListRoles: %v %+v", err, list)
	}

	// Reject path traversal & invalid slugs.
	for _, bad := range []string{"../escape", "Bad Role", "", "a/b"} {
		if _, err := SaveRole(root, RoleFile{Slug: bad, Body: "x"}); !errors.Is(err, errs.BadRequest) {
			t.Errorf("expected BadRequest for slug %q, got %v", bad, err)
		}
	}

	if err := DeleteRole(root, "coder"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetRole(root, "coder"); !errors.Is(err, errs.NotFound) {
		t.Fatalf("expected NotFound after delete, got %v", err)
	}
}

func TestSyncNativeAgentPerProvider(t *testing.T) {
	root := t.TempDir()

	// Claude -> .claude/agents/tofu-reviewer.md
	pClaude, err := SyncNativeAgent(root, RoleFile{
		Slug: "reviewer", Kind: "claude", Note: "Reviews PRs", Owns: "src/", Skills: []string{"anti-slop"}, Body: "Check edge cases.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(pClaude), "/.claude/agents/tofu-reviewer.md") {
		t.Fatalf("unexpected claude path: %s", pClaude)
	}
	raw, _ := os.ReadFile(pClaude)
	if !strings.Contains(string(raw), "name: tofu-reviewer") || !strings.Contains(string(raw), "/anti-slop") {
		t.Fatalf("claude agent content:\n%s", raw)
	}

	// Agy -> .agents/agents/tofu-coder.md
	pAgy, err := SyncNativeAgent(root, RoleFile{
		Slug: "coder", Kind: "agy", Worktree: true, Body: "Write fast Go.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(pAgy), "/.agents/agents/tofu-coder.md") {
		t.Fatalf("unexpected agy path: %s", pAgy)
	}

	// OpenCode -> .opencode/agents/tofu-tester.md with singular permission:
	pOC, err := SyncNativeAgent(root, RoleFile{
		Slug: "tester", Kind: "opencode", Mode: "bypass", Body: "Run tests.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(pOC), "/.opencode/agents/tofu-tester.md") {
		t.Fatalf("unexpected opencode path: %s", pOC)
	}
	rawOC, _ := os.ReadFile(pOC)
	if !strings.Contains(string(rawOC), "permission: allow") {
		t.Fatalf("opencode agent should use singular permission:, got:\n%s", rawOC)
	}

	// Codex -> falls back cleanly to universal .tofu/roles/
	pCodex, err := SyncNativeAgent(root, RoleFile{Slug: "helper", Kind: "codex", Body: "Help."})
	if err != nil || pCodex != "" {
		t.Fatalf("codex should return empty path without error, got (%q, %v)", pCodex, err)
	}
}
