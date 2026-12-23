package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpecsCRUDAndPathSafety(t *testing.T) {
	root := t.TempDir()

	saved, err := SaveSpec(root, Spec{
		Slug:   "auth-flow",
		Title:  "Auth & Session Rotation",
		Status: "approved",
		Body:   "## Goal\nRotate bearer tokens safely.\n\n## Out of Scope\n- OAuth providers\n\n## Verification Criteria\n- go test ./internal/auth/...",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Slug != "auth-flow" || saved.Status != "approved" {
		t.Fatalf("unexpected saved spec: %+v", saved)
	}

	got, err := GetSpec(root, "auth-flow")
	if err != nil || got.Title != "Auth & Session Rotation" || !strings.Contains(got.Body, "Out of Scope") {
		t.Fatalf("GetSpec: %+v %v", got, err)
	}

	list, err := ListSpecs(root)
	if err != nil || len(list) != 1 || list[0].Slug != "auth-flow" {
		t.Fatalf("ListSpecs: %+v %v", list, err)
	}

	// Path traversal & invalid slugs MUST be refused (AGENTS.md Rule 5).
	for _, bad := range []string{"../evil", "a/b", "..", ".env", "foo\\bar", "UPPER_BAD!"} {
		if _, err := SaveSpec(root, Spec{Slug: bad, Title: "x", Body: "y"}); err == nil {
			t.Errorf("SaveSpec should refuse slug %q", bad)
		}
		if _, err := GetSpec(root, bad); err == nil {
			t.Errorf("GetSpec should refuse slug %q", bad)
		}
		if err := DeleteSpec(root, bad); err == nil {
			t.Errorf("DeleteSpec should refuse slug %q", bad)
		}
	}

	// Ensure no file escaped .tofu/specs/.
	if _, err := os.Stat(filepath.Join(root, ".tofu", "specs", "auth-flow.md")); err != nil {
		t.Fatalf("expected spec file inside .tofu/specs: %v", err)
	}

	if err := DeleteSpec(root, "auth-flow"); err != nil {
		t.Fatal(err)
	}
	if list, err := ListSpecs(root); err != nil || len(list) != 0 {
		t.Fatalf("expected empty specs after delete: %+v %v", list, err)
	}
}
