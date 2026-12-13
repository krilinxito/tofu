package files

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func home(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	for _, d := range []string{"code/app/.git", "code/notes", "Documents", ".claude", ".gemini/antigravity", ".config", "AppData/Local", "node_modules/x"} {
		os.MkdirAll(filepath.Join(h, filepath.FromSlash(d)), 0o755)
	}
	os.WriteFile(filepath.Join(h, "code", "readme.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(h, ".claude", ".credentials.json"), []byte("secret"), 0o600)
	return h
}

func names(ds []Dir) string {
	var n []string
	for _, d := range ds {
		n = append(n, d.Name)
	}
	return strings.Join(n, ",")
}

func TestDirsListsVisibleFoldersOnly(t *testing.T) {
	h := home(t)
	l, err := Dirs(h, "")
	if err != nil || names(l.Dirs) != "code,Documents" || !l.Top || l.Parent != "" {
		t.Fatalf("%+v %v", l, err)
	}
	l, err = Dirs(h, "code")
	if err != nil || names(l.Dirs) != "app,notes" || l.Parent != "" || l.Top {
		t.Fatalf("%+v %v", l, err)
	}
	if !l.Dirs[0].Git || l.Dirs[1].Git || l.Dirs[0].Path != "code/app" || l.Dirs[0].Abs != filepath.Join(h, "code", "app") {
		t.Fatalf("entries %+v", l.Dirs)
	}
	if l, _ := Dirs(h, "code/app"); l.Parent != "code" || len(l.Dirs) != 0 {
		t.Fatalf("leaf %+v", l)
	}
}

func TestDirsRefusesHiddenAndEscapes(t *testing.T) {
	h := home(t)
	for _, rel := range []string{".claude", ".gemini/antigravity", "AppData", "AppData/Local", "code/../.claude", "node_modules"} {
		if _, err := Dirs(h, rel); !errors.Is(err, errs.Forbidden) && !errors.Is(err, errs.BadRequest) {
			t.Errorf("%q: %v", rel, err)
		}
	}
	for _, rel := range []string{"..", "../..", "/etc", `C:\Windows`, "code/readme.txt"} {
		if _, err := Dirs(h, rel); err == nil {
			t.Errorf("%q should fail", rel)
		}
	}
	if _, err := Dirs(h, "missing"); !errors.Is(err, errs.NotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestDirsJunctionOutsideHomeIsHidden(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows-only")
	}
	h, outside := home(t), t.TempDir()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(h, "escape"), outside).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
	if l, _ := Dirs(h, ""); strings.Contains(names(l.Dirs), "escape") {
		t.Fatalf("escaping junction listed: %s", names(l.Dirs))
	}
	if _, err := Dirs(h, "escape"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("entering escape: %v", err)
	}
}

func TestResolveAbs(t *testing.T) {
	h := home(t)
	if p, err := ResolveAbs(h, filepath.Join(h, "code")); err != nil || p != filepath.Join(h, "code") {
		t.Fatalf("%q %v", p, err)
	}
	if p, err := ResolveAbs(h, h); err != nil || p != h {
		t.Fatalf("home itself: %q %v", p, err)
	}
	for _, bad := range []string{"", "code", filepath.Dir(h), filepath.Join(h, ".."), filepath.Join(h, ".claude"), filepath.Join(h, "AppData", "Local")} {
		if _, err := ResolveAbs(h, bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}
