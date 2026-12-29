package files

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	// Non-image content (HTML/SVG/text) must be refused by SaveImage.
	if _, err := SaveImage(root, root, []byte("<svg><script>alert(1)</script></svg>")); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("svg accepted: %v", err)
	}
	if _, err := SaveImage(root, root, nil); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("empty accepted: %v", err)
	}
}

func TestSaveAttachment(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".git", "info"), 0o755)

	pdf := []byte("%PDF-1.4\n%test\n")
	rel, err := SaveAttachment(root, root, "Quarterly Report (Q4).pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rel, AttachDir+"/quarterly-report-q4-") || !strings.HasSuffix(rel, ".pdf") {
		t.Fatalf("unexpected pdf rel: %q", rel)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || !bytes.Equal(got, pdf) {
		t.Fatalf("saved pdf mismatch: %v", err)
	}

	// Path traversal in filename is flattened inside .tofu/attachments/ (AGENTS.md rule 5).
	relTrav, err := SaveAttachment(root, root, `..\..\Windows\notes.md`, []byte("# hi"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(relTrav, AttachDir+"/notes-") || !strings.HasSuffix(relTrav, ".md") {
		t.Fatalf("traversal filename not sanitized: %q", relTrav)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(relTrav))); err != nil {
		t.Fatalf("sanitized file missing: %v", err)
	}

	// Images also work via SaveAttachment.
	relImg, err := SaveAttachment(root, root, "mockup.png", tinyPNG)
	if err != nil || !strings.HasPrefix(relImg, AttachDir+"/mockup-") || !strings.HasSuffix(relImg, ".png") {
		t.Fatalf("image via SaveAttachment: rel=%q err=%v", relImg, err)
	}

	// Audio files also work via SaveAttachment.
	for _, ext := range []string{".mp3", ".wav", ".ogg", ".m4a", ".webm"} {
		relAud, err := SaveAttachment(root, root, "voice-note"+ext, []byte("ID3audio"))
		if err != nil || !strings.HasPrefix(relAud, AttachDir+"/voice-note-") || !strings.HasSuffix(relAud, ext) {
			t.Fatalf("audio %s via SaveAttachment: rel=%q err=%v", ext, relAud, err)
		}
	}

	// Workdir outside project root is refused.
	outside := t.TempDir()
	if _, err := SaveAttachment(root, outside, "spec.pdf", pdf); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("outside workdir: %v", err)
	}

	// Disallowed extensions (executables, HTML, SVG) and spoofed images are refused.
	for _, bad := range []struct {
		name string
		data []byte
	}{
		{"evil.exe", []byte("MZ")},
		{"run.bat", []byte("echo hi")},
		{"xss.svg", []byte("<svg></svg>")},
		{"page.html", []byte("<html></html>")},
		{"fake.png", []byte("not a png")},
		{"noext", []byte("hello")},
		{"empty.pdf", nil},
	} {
		if _, err := SaveAttachment(root, root, bad.name, bad.data); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("%s should be refused, got %v", bad.name, err)
		}
	}
}

func TestSearchPaths(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"README.md",
		"src/api.ts",
		"src/lib/apiClient.ts",
		"node_modules/pkg/index.js",
		".git/config",
		".tofu/attachments/secret.pdf",
		".env",
		"keys/server.pem",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte("x"), 0o644)
	}

	got, err := SearchPaths(root, "api", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "src/api.ts" || got[1] != "src/lib/apiClient.ts" {
		t.Fatalf("unexpected search results: %v", got)
	}

	all, err := SearchPaths(root, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if strings.Contains(p, "node_modules") || strings.Contains(p, ".git") || strings.Contains(p, ".tofu") || strings.HasSuffix(p, ".env") || strings.HasSuffix(p, ".pem") {
			t.Fatalf("ignored or secret path leaked: %q", p)
		}
	}
}

func TestPruneAttachments(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	oldTime := now.Add(-31 * 24 * time.Hour)
	newTime := now.Add(-2 * 24 * time.Hour)

	attDir := filepath.Join(root, ".tofu", "attachments")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(attDir, "old.png")
	newFile := filepath.Join(attDir, "new.png")
	subDir := filepath.Join(attDir, "nested")
	os.WriteFile(oldFile, tinyPNG, 0o600)
	os.WriteFile(newFile, tinyPNG, 0o600)
	os.MkdirAll(subDir, 0o755)
	os.Chtimes(oldFile, oldTime, oldTime)
	os.Chtimes(newFile, newTime, newTime)

	// Worktree attachment should also be pruned.
	wtAtt := filepath.Join(root, ".tofu", "worktrees", "feat-a", ".tofu", "attachments")
	os.MkdirAll(wtAtt, 0o755)
	wtOld := filepath.Join(wtAtt, "wt-old.txt")
	os.WriteFile(wtOld, []byte("hi"), 0o600)
	os.Chtimes(wtOld, oldTime, oldTime)

	// Symlink inside attachments pointing outside must NOT be deleted or followed.
	outside := filepath.Join(t.TempDir(), "keep.txt")
	os.WriteFile(outside, []byte("secret"), 0o600)
	os.Chtimes(outside, oldTime, oldTime)
	symPath := filepath.Join(attDir, "escape.txt")
	hasSym := os.Symlink(outside, symPath) == nil

	if n := PruneAttachments(root, 0, now); n != 0 {
		t.Fatalf("maxAge=0 must not prune, got %d", n)
	}
	if n := PruneAttachments(root, 30*24*time.Hour, now); n != 2 {
		t.Fatalf("expected 2 pruned files, got %d", n)
	}
	if _, err := os.Stat(oldFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oldFile should be deleted, err=%v", err)
	}
	if _, err := os.Stat(wtOld); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wtOld should be deleted, err=%v", err)
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("newFile should stay: %v", err)
	}
	if _, err := os.Stat(subDir); err != nil {
		t.Fatalf("subDir should stay: %v", err)
	}
	if hasSym {
		if _, err := os.Stat(outside); err != nil {
			t.Fatalf("symlink target outside root was touched: %v", err)
		}
		if _, err := os.Lstat(symPath); err != nil {
			t.Fatalf("symlink itself should be skipped, err=%v", err)
		}
	}

	// Symlinked .tofu/attachments directory must be refused entirely.
	root2 := t.TempDir()
	extDir := t.TempDir()
	extOld := filepath.Join(extDir, "old.txt")
	os.WriteFile(extOld, []byte("keep"), 0o600)
	os.Chtimes(extOld, oldTime, oldTime)
	os.MkdirAll(filepath.Join(root2, ".tofu"), 0o755)
	if os.Symlink(extDir, filepath.Join(root2, ".tofu", "attachments")) == nil {
		if n := PruneAttachments(root2, 30*24*time.Hour, now); n != 0 {
			t.Fatalf("symlinked attachments dir must not be pruned, got %d", n)
		}
		if _, err := os.Stat(extOld); err != nil {
			t.Fatalf("file behind symlinked attachments dir was deleted: %v", err)
		}
	}
}
