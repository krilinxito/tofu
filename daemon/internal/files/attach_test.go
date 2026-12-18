package files

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Minimal valid 1x1 PNG bytes.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestSaveImage(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".git", "info"), 0o755)

	rel, err := SaveImage(root, root, tinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rel, AttachDir+"/img-") || !strings.HasSuffix(rel, ".png") {
		t.Fatalf("unexpected rel: %q", rel)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || !bytes.Equal(got, tinyPNG) {
		t.Fatalf("saved bytes mismatch: %v", err)
	}
	excl, _ := os.ReadFile(filepath.Join(root, ".git", "info", "exclude"))
	if !strings.Contains(string(excl), ".tofu/attachments/") {
		t.Fatalf("exclude missing rule: %q", string(excl))
	}
	// Idempotent exclude.
	if _, err := SaveImage(root, "", tinyPNG); err != nil {
		t.Fatal(err)
	}
	excl2, _ := os.ReadFile(filepath.Join(root, ".git", "info", "exclude"))
	if strings.Count(string(excl2), ".tofu/attachments/") != 1 {
		t.Fatalf("duplicate exclude rules: %q", string(excl2))
	}

	// Worktree inside project root works too.
	wt := filepath.Join(root, ".tofu", "worktrees", "feat")
	os.MkdirAll(wt, 0o755)
	relWT, err := SaveImage(root, wt, tinyPNG)
	if err != nil {
		t.Fatalf("worktree save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, filepath.FromSlash(relWT))); err != nil {
		t.Fatalf("worktree file missing: %v", err)
	}

	// Working directory outside project root must be refused (AGENTS.md rule 5).
	outside := t.TempDir()
	if _, err := SaveImage(root, outside, tinyPNG); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("outside workdir: %v", err)
	}

	// Non-image content (HTML/SVG/text) must be refused.
	if _, err := SaveImage(root, root, []byte("<svg><script>alert(1)</script></svg>")); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("svg accepted: %v", err)
	}
	if _, err := SaveImage(root, root, nil); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("empty accepted: %v", err)
	}
}
