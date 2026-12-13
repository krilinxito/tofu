package project

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func TestValidFolderName(t *testing.T) {
	for _, ok := range []string{"tofu", "My App", "web-2", "a.b", "über"} {
		if err := ValidFolderName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", ".hidden", "a/b", `a\b`, "a:b", "x?", "end.", "end ", "CON", "com1", "nul.txt", "tab\tname", string(make([]byte, 101))} {
		if err := ValidFolderName(bad); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%q should be refused: %v", bad, err)
		}
	}
}

func TestCreate(t *testing.T) {
	m, _, _ := newManager(t)
	ctx := context.Background()
	parent := t.TempDir()

	p, err := m.Create(ctx, parent, "  plain ", false)
	if err != nil || p.Root != filepath.Join(parent, "plain") || p.ID != "plain" || p.VCS != "" {
		t.Fatalf("%+v %v", p, err)
	}
	if st, err := os.Stat(p.Root); err != nil || !st.IsDir() {
		t.Fatalf("folder not created: %v", err)
	}
	if _, err := m.Create(ctx, parent, "plain", false); !errors.Is(err, errs.Conflict) {
		t.Fatalf("existing folder: %v", err)
	}
	if _, err := m.Create(ctx, parent, "../evil", false); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("bad name: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(parent), "evil")); err == nil {
		t.Fatal("created outside parent")
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	g, err := m.Create(ctx, parent, "With Git", true)
	if err != nil || g.VCS != "git" || g.ID != "with-git" {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := os.Stat(filepath.Join(g.Root, ".git")); err != nil {
		t.Fatalf("no .git: %v", err)
	}
}
