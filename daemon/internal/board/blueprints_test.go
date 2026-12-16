package board

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func pair() store.Team {
	return store.Team{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}, {Role: "dev", Kind: "agy"}}}
}

func TestBlueprintSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Backend pair":     "backend-pair",
		"../../etc/passwd": "etc-passwd",
		"  Ñu & co. v2 ":   "u-co-v2",
		"...":              "",
		"a/b\\c:d":         "a-b-c-d",
		"con":              "con",
	} {
		if got := BlueprintSlug(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestProjectBlueprints(t *testing.T) {
	root := t.TempDir()
	if list, err := ListBlueprints(root); err != nil || len(list) != 0 {
		t.Fatalf("none yet: %v %v", list, err)
	}
	b, err := SaveBlueprint(root, store.Blueprint{Name: "../Backend pair", Team: pair()}, false)
	if err != nil || b.ID != "backend-pair" || b.Source != "project" {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".tofu", "blueprints", "backend-pair.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveBlueprint(root, store.Blueprint{Name: "Backend  pair", Team: pair()}, false); !errors.Is(err, errs.Conflict) {
		t.Fatalf("same file twice: %v", err)
	}
	if _, err := SaveBlueprint(root, store.Blueprint{Name: "Backend pair", Team: pair()}, true); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if _, err := SaveBlueprint(root, store.Blueprint{Name: "!!!", Team: pair()}, false); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("no slug: %v", err)
	}
	// Odd files are skipped, not fatal.
	d := filepath.Join(root, ".tofu", "blueprints")
	os.WriteFile(filepath.Join(d, "broken.json"), []byte("{"), 0o644)
	os.WriteFile(filepath.Join(d, "Upper.json"), []byte(`{"name":"x","team":{"members":[{"role":"orchestrator"}]}}`), 0o644)
	os.WriteFile(filepath.Join(d, "notes.txt"), []byte("hi"), 0o644)
	list, err := ListBlueprints(root)
	if err != nil || len(list) != 1 || list[0].Name != "Backend pair" || len(list[0].Team.Members) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestLinkedBlueprintsFolderRefused(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".tofu"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, ".tofu", "blueprints")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(outside, "x.json"), []byte(`{"name":"x","team":{"members":[{"role":"orchestrator"}]}}`), 0o644)
	if _, err := SaveBlueprint(root, store.Blueprint{Name: "x", Team: pair()}, true); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("write through a link out: %v", err)
	}
	if _, err := ListBlueprints(root); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("read through a link out: %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Fatalf("wrote outside: %v", entries)
	}
}
