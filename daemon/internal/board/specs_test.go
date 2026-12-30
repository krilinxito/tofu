package board

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestSpecsFrontmatterEdgeCasesAndJunctionSafety(t *testing.T) {
	root := t.TempDir()
	// CRLF & trailing spaces on closing frontmatter delimiter + no trailing newline.
	dir := filepath.Join(root, ".tofu", "specs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := "--- \r\ntitle: Edge Spec\r\nstatus: draft\r\n---   "
	if err := os.WriteFile(filepath.Join(dir, "edge.md"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := GetSpec(root, "edge")
	if err != nil {
		t.Fatalf("GetSpec edge: %v", err)
	}
	if got.Title != "Edge Spec" || got.Status != "draft" || got.Body != "" {
		t.Fatalf("unexpected parsed spec: %+v", got)
	}

	// SaveSpec with \r in title must strip \r and leave no temp files behind.
	if _, err := SaveSpec(root, Spec{Slug: "clean", Title: "Clean\rTitle", Body: "body"}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file in specs dir: %s", e.Name())
		}
	}

	// Windows NTFS junction pointing outside project root MUST be refused (AGENTS.md Rule 5).
	if runtime.GOOS == "windows" {
		base := t.TempDir()
		proj := filepath.Join(base, "proj")
		outside := filepath.Join(base, "outside")
		os.MkdirAll(filepath.Join(proj, ".tofu"), 0o755)
		os.MkdirAll(outside, 0o755)
		os.WriteFile(filepath.Join(outside, "leak.md"), []byte("---\ntitle: Leak\n---\nsecret"), 0o644)
		junc := filepath.Join(proj, ".tofu", "specs")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", junc, outside).CombinedOutput(); err != nil {
			t.Skipf("mklink /J: %v %s", err, out)
		}
		if _, err := ListSpecs(proj); err == nil {
			t.Fatal("ListSpecs must refuse escaping junction at .tofu/specs")
		}
		if _, err := GetSpec(proj, "leak"); err == nil {
			t.Fatal("GetSpec must refuse escaping junction at .tofu/specs")
		}
		if _, err := SaveSpec(proj, Spec{Slug: "pwn", Title: "x", Body: "y"}); err == nil {
			t.Fatal("SaveSpec must refuse escaping junction at .tofu/specs")
		}
		if err := DeleteSpec(proj, "leak"); err == nil {
			t.Fatal("DeleteSpec must refuse escaping junction at .tofu/specs")
		}
	}
}

// What `tofu spec get` prints can be written back, and what an agent leaves
// out stays as it was.
func TestUpdateSpecKeepsWhatIsLeftOut(t *testing.T) {
	root := t.TempDir()
	if _, err := UpdateSpec(root, Spec{Slug: "slug", Title: "Slugify", Status: "approved", Body: "# slugify\n\n## Goal\nShort."}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		in     Spec
		status string
	}{
		{"as printed", Spec{Body: "# Slugify [slug] (approved)\n\n# slugify\n\n## Goal\nShort."}, "approved"},
		{"as the file is", Spec{Body: "---\r\ntitle: Slugify\r\nstatus: approved\r\n---\r\n\r\n# slugify\r\n\r\n## Goal\r\nShort."}, "approved"},
		{"only the text", Spec{Body: "# slugify\n\n## Goal\nShort."}, "approved"},
		{"only the status", Spec{Status: "done"}, "done"},
	} {
		c.in.Slug = "slug"
		got, err := UpdateSpec(root, c.in)
		if err != nil || got.Title != "Slugify" || got.Status != c.status || got.Body != "# slugify\n\n## Goal\nShort." {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
	if _, err := UpdateSpec(root, Spec{Slug: "new", Status: "done"}); err == nil {
		t.Error("a new spec needs a body")
	}
}
