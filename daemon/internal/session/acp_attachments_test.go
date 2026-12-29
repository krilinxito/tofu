package session

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/acp"
)

var acpTinyPNG = []byte{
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

func TestBuildACPPromptBlocks(t *testing.T) {
	cwd := t.TempDir()
	attDir := filepath.Join(cwd, ".tofu", "attachments")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(attDir, "mockup-abcd1234.png")
	audPath := filepath.Join(attDir, "voice-abcd1234.mp3")
	txtPath := filepath.Join(attDir, "notes-abcd1234.md")
	pdfPath := filepath.Join(attDir, "spec-abcd1234.pdf")
	bigTxtPath := filepath.Join(attDir, "huge-abcd1234.log")

	os.WriteFile(imgPath, acpTinyPNG, 0o600)
	os.WriteFile(audPath, []byte("ID3fake-mp3-bytes"), 0o600)
	os.WriteFile(txtPath, []byte("# Design Notes\nKeep it minimal."), 0o600)
	os.WriteFile(pdfPath, []byte("%PDF-1.4 binary"), 0o600)
	os.WriteFile(bigTxtPath, []byte(strings.Repeat("a", acpMaxInlineTextBytes+128)), 0o600)

	// Repo file mentioned via normal @path must NEVER be auto-inlined.
	os.MkdirAll(filepath.Join(cwd, "src"), 0o755)
	os.WriteFile(filepath.Join(cwd, "src", "main.go"), []byte("package main\n"), 0o600)

	fullCaps := acp.AgentCapabilities{
		PromptCapabilities: json.RawMessage(`{"image":true,"audio":true,"embeddedContext":true}`),
	}

	prompt := "@.tofu/attachments/mockup-abcd1234.png @.tofu/attachments/voice-abcd1234.mp3 @.tofu/attachments/notes-abcd1234.md @.tofu/attachments/spec-abcd1234.pdf @.tofu/attachments/huge-abcd1234.log\nCompare with @src/main.go"
	got := buildACPPromptBlocks(cwd, prompt, fullCaps)

	if len(got.ImagePaths) != 1 || got.ImagePaths[0] != imgPath {
		t.Fatalf("unexpected ImagePaths: %v", got.ImagePaths)
	}
	if got.FileCount != 4 {
		t.Fatalf("expected 4 non-image attachments, got %d", got.FileCount)
	}
	// Blocks: 0=text, 1=image, 2=audio, 3=resource (notes.md). pdf + huge.log stay on disk as hints.
	if len(got.Blocks) != 4 {
		t.Fatalf("expected 4 content blocks, got %d: %+v", len(got.Blocks), got.Blocks)
	}
	if got.Blocks[0].Type != "text" ||
		!strings.Contains(got.Blocks[0].Text, "[Attached file on disk: .tofu/attachments/spec-abcd1234.pdf") ||
		!strings.Contains(got.Blocks[0].Text, "[Attached file on disk: .tofu/attachments/huge-abcd1234.log") {
		t.Fatalf("expected disk hints in text block, got %q", got.Blocks[0].Text)
	}
	if got.Blocks[1].Type != "image" || got.Blocks[1].MimeType != "image/png" || got.Blocks[1].Data != base64.StdEncoding.EncodeToString(acpTinyPNG) {
		t.Fatalf("unexpected image block: %+v", got.Blocks[1])
	}
	if got.Blocks[2].Type != "audio" || got.Blocks[2].MimeType != "audio/mpeg" || got.Blocks[2].Data != base64.StdEncoding.EncodeToString([]byte("ID3fake-mp3-bytes")) {
		t.Fatalf("unexpected audio block: %+v", got.Blocks[2])
	}
	if got.Blocks[3].Type != "resource" || got.Blocks[3].Resource == nil ||
		got.Blocks[3].Resource.MimeType != "text/markdown" ||
		got.Blocks[3].Resource.Text != "# Design Notes\nKeep it minimal." ||
		!strings.HasPrefix(got.Blocks[3].Resource.URI, "file:///") {
		t.Fatalf("unexpected resource block: %+v", got.Blocks[3])
	}

	// Without server capabilities, nothing is inlined; disk hints are appended instead,
	// while ImagePaths is still recorded for chat thumbnails.
	noCaps := acp.AgentCapabilities{}
	gotNoCaps := buildACPPromptBlocks(cwd, "@.tofu/attachments/mockup-abcd1234.png @.tofu/attachments/notes-abcd1234.md\nhello", noCaps)
	if len(gotNoCaps.Blocks) != 1 {
		t.Fatalf("expected text-only when server lacks caps, got %d blocks", len(gotNoCaps.Blocks))
	}
	if len(gotNoCaps.ImagePaths) != 1 {
		t.Fatalf("expected ImagePaths populated even without inline image cap, got %v", gotNoCaps.ImagePaths)
	}
	if !strings.Contains(gotNoCaps.Blocks[0].Text, "[Attached image on disk: .tofu/attachments/mockup-abcd1234.png") ||
		!strings.Contains(gotNoCaps.Blocks[0].Text, "[Attached file on disk: .tofu/attachments/notes-abcd1234.md") {
		t.Fatalf("missing disk fallback hints: %q", gotNoCaps.Blocks[0].Text)
	}
}

func TestBuildACPPromptBlocksRefusesTraversalAndSymlinks(t *testing.T) {
	cwd := t.TempDir()
	attDir := filepath.Join(cwd, ".tofu", "attachments")
	os.MkdirAll(attDir, 0o755)

	secret := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(secret, []byte("TOP_SECRET"), 0o600)
	os.WriteFile(filepath.Join(cwd, "outside.png"), acpTinyPNG, 0o600)
	symPath := filepath.Join(attDir, "link.txt")
	_ = os.Symlink(secret, symPath)

	caps := acp.AgentCapabilities{
		PromptCapabilities: json.RawMessage(`{"image":true,"audio":true,"embeddedContext":true}`),
	}
	prompt := "@.tofu/attachments/../../outside.png @.tofu/attachments/.. @.tofu/attachments/link.txt"
	got := buildACPPromptBlocks(cwd, prompt, caps)
	if len(got.Blocks) != 1 || len(got.ImagePaths) != 0 || got.FileCount != 0 {
		t.Fatalf("traversal or symlink should be ignored, got blocks=%d imgs=%v files=%d", len(got.Blocks), got.ImagePaths, got.FileCount)
	}
	if strings.Contains(got.Blocks[0].Text, "TOP_SECRET") {
		t.Fatalf("symlink contents leaked into prompt")
	}
}
