package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var ctx = context.Background()

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestInitIsIdempotent(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("*.png binary"), 0o644)
	os.MkdirAll(filepath.Join(root, ".tofu"), 0o755)
	os.WriteFile(filepath.Join(root, ".tofu", "roadmap.md"), []byte("## mine\n"), 0o644)

	done, err := Init(ctx, root, "My app")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".tofu/project.toml", ".tofu/cards/.gitkeep", ".gitattributes"}; !slices.Equal(done, want) {
		t.Fatalf("created %v, want %v", done, want)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".tofu", "roadmap.md")); string(b) != "## mine\n" {
		t.Fatalf("roadmap overwritten: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".gitattributes")); string(b) != "*.png binary\n"+gitattributes+"\n" {
		t.Fatalf(".gitattributes: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".git", "info", "exclude")); !strings.Contains(string(b), "/.tofu/worktrees/") {
		t.Fatalf("exclude: %q", b)
	}
	s, err := ReadSettings(root)
	if err != nil || s.Name != "My app" || s.DefaultAgent != "claude" {
		t.Fatalf("settings: %+v %v", s, err)
	}
	if again, err := Init(ctx, root, "Other"); err != nil || len(again) != 0 {
		t.Fatalf("second run: %v %v", again, err)
	}
	// Not a repository: no git step.
	plain := t.TempDir()
	if done, err := Init(ctx, plain, "x"); err != nil || len(done) != 4 {
		t.Fatalf("plain folder: %v %v", done, err)
	}
}

func TestSettingsLoosely(t *testing.T) {
	root := t.TempDir()
	if s, err := ReadSettings(root); err != nil || s.Name != "" {
		t.Fatalf("none: %+v %v", s, err)
	}
	os.MkdirAll(filepath.Join(root, ".tofu"), 0o755)
	os.WriteFile(filepath.Join(root, ".tofu", "project.toml"), []byte("name = \"x\"\nrequires = [\"Adobe\", \"gpu\"]\nport_base = 4000\n"), 0o644)
	s, err := ReadSettings(root)
	if err != nil || !slices.Equal(s.Missing([]string{"adobe"}), []string{"gpu"}) {
		t.Fatalf("%+v %v", s, err)
	}
	os.WriteFile(filepath.Join(root, ".tofu", "project.toml"), []byte("name = "), 0o644)
	if _, err := ReadSettings(root); err == nil {
		t.Fatal("broken toml read")
	}
}

func TestLayout(t *testing.T) {
	root := t.TempDir()
	if l, err := ReadLayout(root); err != nil || len(l.Sessions) != 0 {
		t.Fatalf("none: %+v %v", l, err)
	}
	l := Layout{Sessions: []LayoutSession{{Title: "Search", Agents: []LayoutAgent{{Kind: "claude", Worktree: "search"}, {Kind: "shell"}}}}}
	if err := WriteLayout(root, l); err != nil {
		t.Fatal(err)
	}
	got, err := ReadLayout(root)
	if err != nil || len(got.Sessions) != 1 || len(got.Sessions[0].Agents) != 2 || got.Sessions[0].Agents[0].Worktree != "search" {
		t.Fatalf("%+v %v", got, err)
	}
	// What a pulled file may hold that makes no sense is dropped.
	os.WriteFile(filepath.Join(root, ".tofu", "layout.json"), []byte(`{"sessions":[{"title":"a","agents":[{"kind":"../x"},{"kind":"claude","worktree":"../../out"}]},{"title":"b","agents":[{"kind":"agy","worktree":"ok-1"}]}]}`), 0o644)
	if got, err := ReadLayout(root); err != nil || len(got.Sessions) != 1 || got.Sessions[0].Title != "b" {
		t.Fatalf("bad entries kept: %+v %v", got, err)
	}
}

func TestFetch(t *testing.T) {
	// An "upstream" repository, cloned like from another device, then pulled.
	up := t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(up, "a.txt"), []byte("1"), 0o644)
	git(t, up, "add", ".")
	git(t, up, "commit", "-qm", "one")

	into := t.TempDir()
	root, cloned, err := Fetch(ctx, "file://"+filepath.ToSlash(up), into)
	if err != nil || !cloned || filepath.Base(root) != filepath.Base(up) {
		t.Fatalf("clone: %s %v %v", root, cloned, err)
	}
	if _, _, err := Fetch(ctx, "file://"+filepath.ToSlash(up), into); err == nil {
		t.Fatal("cloned over an existing folder")
	}
	os.MkdirAll(filepath.Join(up, ".tofu", "cards"), 0o755)
	os.WriteFile(filepath.Join(up, ".tofu", "cards", "01A.md"), []byte("---\ntitle: from the PC\n---\n"), 0o644)
	git(t, up, "add", ".")
	git(t, up, "commit", "-qm", "card")
	if again, cloned, err := Fetch(ctx, root, into); err != nil || cloned || again != root {
		t.Fatalf("pull: %v %v", cloned, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".tofu", "cards", "01A.md")); err != nil {
		t.Fatal("the card didn't arrive:", err)
	}
	if _, _, err := Fetch(ctx, "--upload-pack=x", into); err == nil {
		t.Fatal("an option taken as a repository")
	}
	plain := t.TempDir()
	if r, cloned, err := Fetch(ctx, plain, into); err != nil || cloned || r == "" {
		t.Fatalf("plain folder: %v %v", cloned, err)
	}
}
