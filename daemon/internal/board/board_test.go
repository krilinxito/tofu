package board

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

const spec = `---
id: 01JF000
title: Add PDF viewer
status: doing            # todo | doing | review | done
milestone: v0.2
session: 01JFSESSION
device: pc
branch: tofu/pdf-viewer
created: 2026-12-13
owner: someone
custom_tag: keeps-me
---
Free-form notes.

- [ ] pages
`

func TestParseSpecCard(t *testing.T) {
	c := Parse("01JF000", []byte(strings.ReplaceAll(spec, "\n", "\r\n")))
	if c.Title != "Add PDF viewer" || c.Status != Doing || c.Milestone != "v0.2" || c.Session != "01JFSESSION" || c.Device != "pc" ||
		c.Branch != "tofu/pdf-viewer" || c.Created != "2026-12-13" || c.Body != "Free-form notes.\n\n- [ ] pages" {
		t.Fatalf("%+v", c)
	}
	if c.Owner != "someone" {
		t.Fatalf("owner: %q", c.Owner)
	}
	if len(c.Extra) != 1 || c.Extra[0] != [2]string{"custom_tag", "keeps-me"} {
		t.Fatalf("extra: %v", c.Extra)
	}
	// Written back and read again: the same card, unknown keys kept.
	again := Parse("01JF000", c.Bytes())
	again.ETag, c.ETag = "", ""
	if again.Title != c.Title || again.Body != c.Body || again.Status != c.Status || len(again.Extra) != 1 {
		t.Fatalf("round trip: %+v", again)
	}
}

func TestParseLoosely(t *testing.T) {
	for name, tc := range map[string]struct{ in, title, status, body string }{
		"no front matter":  {"# Fix login\nsteps", "Fix login", Todo, "# Fix login\nsteps"},
		"unclosed":         {"---\ntitle: x\n", "---", Todo, "---\ntitle: x"},
		"odd status":       {"---\ntitle: A\nstatus: archived\n---\n", "A", Todo, ""},
		"blocked status":   {"---\ntitle: B\nstatus: blocked\n---\n", "B", Blocked, ""},
		"quoted title":     {"---\ntitle: \"Fix: a \\\"bug\\\"\"\n---\nb", `Fix: a "bug"`, Todo, "b"},
		"single quoted":    {"---\ntitle: 'it''s'\n---\n", "it's", Todo, ""},
		"no title, body":   {"---\nstatus: done\n---\nWrite docs\nmore", "Write docs", Done, "Write docs\nmore"},
		"garbage lines":    {"---\n: x\nnot a pair\n  indented: y\ntitle: T\n---\n", "T", Todo, ""},
		"empty":            {"", "", Todo, ""},
		"binary-ish bytes": {"\x00\xff---", "\x00\xff---", Todo, "\x00\xff---"},
	} {
		c := Parse("x", []byte(tc.in))
		if c.Title != tc.title || c.Status != tc.status || c.Body != tc.body {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestQuotedValuesRoundTrip(t *testing.T) {
	for _, title := range []string{"Fix: login", "# not a comment", `say "hi"`, "a # b", "ends with space ", "ñandú y café", "plain title"} {
		c := Card{ID: "a", Title: title, Status: Todo, Milestone: "v1: beta"}
		got := Parse("a", c.Bytes())
		if got.Title != title || got.Milestone != "v1: beta" {
			t.Errorf("%q → %q / %q", title, got.Title, got.Milestone)
		}
	}
}

func TestCardsOnDisk(t *testing.T) {
	root := t.TempDir()
	if cs, err := List(root); err != nil || len(cs) != 0 {
		t.Fatalf("no board: %v %v", cs, err)
	}
	c, err := Create(root, "01A", Card{Title: "First", Body: "notes\r\nmore"})
	if err != nil || c.Status != Todo || c.ETag == "" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Create(root, "01A", Card{Title: "again"}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("same id: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(root, ".tofu", "cards", "01A.md"))
	if !strings.HasPrefix(string(b), "---\nid: 01A\ntitle: First\nstatus: todo\n---\nnotes\nmore\n") {
		t.Fatalf("file: %q", b)
	}
	up, err := Update(root, "01A", c.ETag, func(x *Card) { x.Status = Doing })
	if err != nil || up.Status != Doing || up.ETag == c.ETag {
		t.Fatalf("update: %+v %v", up, err)
	}
	if _, err := Update(root, "01A", c.ETag, func(x *Card) { x.Status = Done }); !errors.Is(err, errs.Conflict) {
		t.Fatalf("stale etag: %v", err)
	}
	if _, err := Update(root, "01A", "", func(x *Card) { x.Status = "later" }); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("bad status: %v", err)
	}
	if _, err := Update(root, "01A", "", func(x *Card) { x.Title = "two\nlines" }); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("two-line title: %v", err)
	}
	os.WriteFile(filepath.Join(root, ".tofu", "cards", "notes.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, ".tofu", "cards", "bad name.md"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(root, ".tofu", "cards", "dir.md"), 0o755)
	if cs, _ := List(root); len(cs) != 1 || cs[0].ID != "01A" {
		t.Fatalf("list: %+v", cs)
	}
	if err := Delete(root, "01A", c.ETag); !errors.Is(err, errs.Conflict) {
		t.Fatalf("delete stale: %v", err)
	}
	if err := Delete(root, "01A", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Get(root, "01A"); !errors.Is(err, errs.NotFound) {
		t.Fatalf("gone: %v", err)
	}
}

// Card ids become file names: nothing may leave .tofu/cards (S5).
func TestCardPathsStayInside(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"../x", "..", "a/b", `a\b`, "C:x", "", ".hidden", "-x", "a.md", strings.Repeat("a", 65), "a\x00b"} {
		if _, err := Create(root, id, Card{Title: "t"}); !errors.Is(err, errs.BadRequest) {
			t.Errorf("create %q: %v", id, err)
		}
		if _, err := Get(root, id); !errors.Is(err, errs.BadRequest) {
			t.Errorf("get %q: %v", id, err)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(root)); len(entries) == 0 {
		t.Fatal("temp dir vanished")
	}
}

func TestLinkedBoardFolderRefused(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	link := filepath.Join(root, ".tofu")
	if runtime.GOOS == "windows" {
		// A junction needs no privilege, unlike a symlink.
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(root, "01A", Card{Title: "x"}); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("create through a link out: %v", err)
	}
	if _, err := PutRoadmap(root, "", "## v1\n"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("roadmap through a link out: %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("wrote outside: %v", entries)
	}
}

func TestRoadmap(t *testing.T) {
	root := t.TempDir()
	r, err := GetRoadmap(root)
	if err != nil || r.ETag != "" || len(r.Milestones) != 0 {
		t.Fatalf("none: %+v %v", r, err)
	}
	text := "# Roadmap\nintro\n- [ ] not in a milestone\n\n## v0.2 Files\n- [x] tree\n- [ ] viewer\nsome words\n## v0.3\n* [ ] board\n"
	r, err = PutRoadmap(root, "", text)
	if err != nil || r.ETag == "" {
		t.Fatal(err)
	}
	if len(r.Milestones) != 2 || r.Milestones[0].Title != "v0.2 Files" || len(r.Milestones[0].Items) != 2 ||
		!r.Milestones[0].Items[0].Done || r.Milestones[1].Items[0].Text != "board" {
		t.Fatalf("%+v", r.Milestones)
	}
	if _, err := PutRoadmap(root, "", "x"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("stale: %v", err)
	}
	if got, _ := GetRoadmap(root); got.ETag != r.ETag || got.Text != text {
		t.Fatalf("read back: %+v", got)
	}
}
