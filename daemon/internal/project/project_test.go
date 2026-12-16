package project

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

var ctx = context.Background()

func newManager(t *testing.T) (*Manager, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := NewManager(st, filepath.Join(dir, "scratch"))
	if err := m.Bootstrap(ctx, nil); err != nil {
		t.Fatal(err)
	}
	return m, st, dir
}

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(append([]string{t.TempDir()}, parts...)...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNormalizeRoot(t *testing.T) {
	dir := mkdir(t, "proj")
	file := filepath.Join(dir, "f.txt")
	os.WriteFile(file, []byte("x"), 0o644)

	if got, err := NormalizeRoot(dir + string(filepath.Separator)); err != nil || got != dir {
		t.Fatalf("trailing separator: %q %v", got, err)
	}
	if got, err := NormalizeRoot(filepath.Join(dir, "sub", "..")); err != nil || got != dir {
		t.Fatalf("dot-dot cleaned: %q %v", got, err)
	}
	bad := []string{"", "   ", "relative/dir", `.\x`, `\\server\share\repo`, "//server/share", filepath.Join(dir, "missing"), file}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:relative`, `\rooted-without-drive`)
	}
	for _, p := range bad {
		if _, err := NormalizeRoot(p); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%q: want BadRequest, got %v", p, err)
		}
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"TOFU":                   "tofu",
		"My Cool App":            "my-cool-app",
		"__x__":                  "x",
		"Año 2026!":              "a-o-2026",
		"...":                    "project",
		strings.Repeat("ab", 30): strings.Repeat("ab", 18),
	}
	for in, want := range cases {
		if got := Slugify(in); got != want || !config.ValidSlug(got) {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScrubRemote(t *testing.T) {
	cases := map[string]string{
		"https://user:ghp_secret@github.com/me/repo.git": "https://github.com/me/repo.git",
		"https://ghp_secret@github.com/me/repo.git":      "https://github.com/me/repo.git",
		"https://github.com/me/repo.git":                 "https://github.com/me/repo.git",
		"git@github.com:me/repo.git":                     "git@github.com:me/repo.git",
		"ssh://git@github.com/me/repo.git":               "ssh://git@github.com/me/repo.git",
		"ssh://git:pw@github.com/me/repo.git":            "ssh://github.com/me/repo.git",
		"https://%zz@bad":                                "",
	}
	for in, want := range cases {
		if got := ScrubRemote(in); got != want {
			t.Errorf("ScrubRemote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBootstrapScratchAndConfig(t *testing.T) {
	m, _, dir := newManager(t)
	cfgRoot := mkdir(t, "fromcfg")
	err := m.Bootstrap(ctx, []config.Project{
		{Slug: "cfg", Root: cfgRoot},
		{Slug: "gone", Root: filepath.Join(dir, "does-not-exist")},
		{Slug: ScratchSlug, Root: cfgRoot},
	})
	if err != nil {
		t.Fatal(err)
	}
	ps, _ := m.List(ctx)
	got := map[string]store.Project{}
	for _, p := range ps {
		got[p.ID] = p
	}
	if len(ps) != 2 || got["cfg"].Source != store.SourceConfig || got[ScratchSlug].Source != store.SourceBuiltin {
		t.Fatalf("%+v", ps)
	}
	if got[ScratchSlug].Root != filepath.Join(dir, "scratch") {
		t.Fatalf("scratch root %q", got[ScratchSlug].Root)
	}
	if st, err := os.Stat(got[ScratchSlug].Root); err != nil || !st.IsDir() {
		t.Fatal("scratch folder not created")
	}
}

func TestAdd(t *testing.T) {
	m, _, _ := newManager(t)
	root := mkdir(t, "My App")
	p, err := m.Add(ctx, root, "")
	if err != nil || p.ID != "my-app" || p.Source != store.SourceAPI || p.VCS != "" || p.Name != "My App" {
		t.Fatalf("%+v %v", p, err)
	}
	// Same folder again (any spelling) → same project.
	again := root + string(filepath.Separator)
	if runtime.GOOS == "windows" {
		again = strings.ToUpper(root)
	}
	if p2, err := m.Add(ctx, again, ""); err != nil || p2.ID != "my-app" {
		t.Fatalf("idempotent add: %+v %v", p2, err)
	}
	// Another folder with the same name → suffixed slug.
	if p3, err := m.Add(ctx, mkdir(t, "my-app"), ""); err != nil || p3.ID != "my-app-2" {
		t.Fatalf("collision: %+v %v", p3, err)
	}
	// A folder named scratch never takes the built-in slug.
	if p4, err := m.Add(ctx, mkdir(t, "Scratch"), ""); err != nil || p4.ID != "scratch-2" {
		t.Fatalf("reserved: %+v %v", p4, err)
	}
	if _, err := m.Add(ctx, mkdir(t, "x"), "my-app"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("explicit taken slug: %v", err)
	}
	if _, err := m.Add(ctx, mkdir(t, "y"), "Bad Slug"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("bad slug: %v", err)
	}
	if _, err := m.Add(ctx, "relative", ""); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("relative: %v", err)
	}
}

func TestAddDetectsGitAndScrubsRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	m, _, _ := newManager(t)
	root := mkdir(t, "repo")
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://me:ghp_secret@github.com/me/repo.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	p, err := m.Add(ctx, root, "")
	if err != nil || p.VCS != "git" || p.Remote != "https://github.com/me/repo.git" {
		t.Fatalf("%+v %v", p, err)
	}
}

// A folder added before `git init` becomes a git project once it is one,
// and stops being one when its .git goes.
func TestGitNoticedAfterAdding(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	m, _, _ := newManager(t)
	root := mkdir(t, "later")
	p, err := m.Add(ctx, root, "")
	if err != nil || p.VCS != "" {
		t.Fatalf("%+v %v", p, err)
	}
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if got, err := m.Get(ctx, p.ID); err != nil || got.VCS != "git" {
		t.Fatalf("get after init: %+v %v", got, err)
	}
	if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	list, err := m.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		if x.ID == p.ID && x.VCS != "" {
			t.Fatalf("still git after .git went: %+v", x)
		}
	}
	if again, _ := m.Add(ctx, root, ""); again.VCS != "" {
		t.Fatalf("add again: %+v", again)
	}
}

func TestRemove(t *testing.T) {
	m, st, _ := newManager(t)
	p, _ := m.Add(ctx, mkdir(t, "app"), "")
	m.Bootstrap(ctx, []config.Project{{Slug: "cfg", Root: mkdir(t, "cfg")}})

	if err := m.Remove(ctx, ScratchSlug); !errors.Is(err, errs.Conflict) {
		t.Fatalf("builtin: %v", err)
	}
	if err := m.Remove(ctx, "cfg"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("config: %v", err)
	}
	if err := m.Remove(ctx, "nope"); !errors.Is(err, errs.NotFound) {
		t.Fatalf("missing: %v", err)
	}
	st.InsertSession(ctx, store.Session{ID: "S1", ProjectID: p.ID})
	if err := m.Remove(ctx, p.ID); !errors.Is(err, errs.Conflict) {
		t.Fatalf("live session: %v", err)
	}
	st.UpdateSession(ctx, store.Session{ID: "S1", EndedAt: 5})
	if err := m.Remove(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Root); err != nil {
		t.Fatal("remove must never delete the folder")
	}
	if _, err := st.GetSession(ctx, "S1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("history should go with the project")
	}
}

func TestArchive(t *testing.T) {
	m, _, _ := newManager(t)
	cfgRoot := mkdir(t, "fromcfg")
	boot := func() {
		if err := m.Bootstrap(ctx, []config.Project{{Slug: "cfg", Root: cfgRoot}}); err != nil {
			t.Fatal(err)
		}
	}
	boot()
	for _, slug := range []string{ScratchSlug, "cfg"} {
		if p, err := m.Archive(ctx, slug, true); err != nil || !p.Archived {
			t.Fatalf("%s: %+v %v", slug, p, err)
		}
	}
	boot() // the daemon starting again keeps them archived
	for _, slug := range []string{ScratchSlug, "cfg"} {
		if p, _ := m.Get(ctx, slug); !p.Archived {
			t.Fatalf("%s lost its archive on bootstrap", slug)
		}
	}
	if p, err := m.Archive(ctx, "cfg", false); err != nil || p.Archived {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := m.Archive(ctx, "nope", true); !errors.Is(err, errs.NotFound) {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfgRoot); err != nil {
		t.Fatal("the folder must stay")
	}
}
