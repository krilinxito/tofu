package transcript

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func write(t *testing.T, s string) Source {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return Source{Path: p, Kind: "claude"}
}

func user(s string) string { return fmt.Sprintf(`{"type":"user","message":{"content":%q}}`+"\n", s) }
func said(s string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"text","text":%q}]}}`+"\n", s)
}

func texts(items []agent.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Text)
	}
	return out
}

// Reading backwards page by page gives the same items as reading forwards,
// however the blocks cut the lines.
func TestPagesJoin(t *testing.T) {
	var b strings.Builder
	for i := range 400 {
		b.WriteString(user(fmt.Sprintf("ask %d", i)))
		b.WriteString(`{"type":"last-prompt"}` + "\n\n")
		b.WriteString(said(fmt.Sprintf("answer %d %s", i, strings.Repeat("ñ", i*9))))
		if i%90 == 0 { // a line longer than several blocks
			b.WriteString(`{"type":"api-request-blob","x":"` + strings.Repeat("y", 3*blockSize) + `"}` + "\n")
		}
	}
	src := write(t, b.String())
	all, err := After(src, 0)
	if err != nil || len(all.Items) != 800 && all.End == int64(b.Len()) {
		t.Fatal(len(all.Items), err)
	}
	for all.End < int64(b.Len()) {
		p, err := After(src, all.End)
		if err != nil || p.End == all.End {
			t.Fatal("stuck", err)
		}
		all.Items, all.End = append(all.Items, p.Items...), p.End
	}
	var back []agent.Item
	end, pages := int64(-1), 0
	for end != 0 {
		p, err := Before(src, end, 50)
		if err != nil {
			t.Fatal(err)
		}
		if pages++; pages > 30 {
			t.Fatal("not getting anywhere")
		}
		if len(p.Items) > 0 && p.Items[0].Kind != agent.ItemUser {
			t.Errorf("page starts at %q", p.Items[0].Text)
		}
		back, end = append(p.Items, back...), p.Start
	}
	if len(back) != 800 || !reflect.DeepEqual(back, all.Items) {
		t.Fatalf("%d backwards, %d forwards", len(back), len(all.Items))
	}
}

// The agent may be in the middle of writing a line.
func TestPartialLine(t *testing.T) {
	whole := user("one") + said("two")
	next := said("three")
	src := write(t, whole+next[:20])
	p, err := Before(src, -1, 10)
	if err != nil || p.End != int64(len(whole)) || !reflect.DeepEqual(texts(p.Items), []string{"one", "two"}) {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = After(src, p.End); err != nil || len(p.Items) != 0 || p.End != int64(len(whole)) {
		t.Fatalf("%+v %v", p, err)
	}
	os.WriteFile(src.Path, []byte(whole+next), 0o600)
	if p, _ = After(src, p.End); !reflect.DeepEqual(texts(p.Items), []string{"three"}) || p.End != int64(len(whole+next)) {
		t.Fatalf("%+v", p)
	}
	for _, s := range []string{"", "\n", next[:20]} {
		if p, err := Before(write(t, s), -1, 10); err != nil || len(p.Items) != 0 {
			t.Fatalf("%q: %+v %v", s, p, err)
		}
	}
}

func TestCheck(t *testing.T) {
	home := t.TempDir()
	d := DefaultDirs(home, filepath.Join(home, "other"))
	mk := func(parts ...string) string {
		p := filepath.Join(append([]string{home}, parts...)...)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o600)
		return p
	}
	for _, p := range []string{
		mk(".claude", "projects", "x", "a.jsonl"), mk("other", "projects", "x", "a.jsonl"),
		mk(".claude", "projects", "x", "a", "subagents", "agent-1.jsonl"),
		mk(".gemini", "antigravity-cli", "brain", "c", ".system_generated", "logs", "transcript_full.jsonl"),
	} {
		if err := d.Check(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	dir := filepath.Join(home, ".claude", "projects", "dir.jsonl")
	os.MkdirAll(dir, 0o755)
	for _, p := range []string{
		"", "a.jsonl", dir,
		mk(".claude", ".credentials.json"), mk(".claude", "history.jsonl"), mk("secret.jsonl"),
		mk(".claude", "projects", "x", "notes.txt"), mk(".claude", "projects-evil", "a.jsonl"),
		filepath.Join(home, ".claude", "projects") + string(filepath.Separator) + filepath.Join("..", "history.jsonl"),
		filepath.Join(home, ".claude", "projects", "x") + "/../../history.jsonl",
	} {
		if err := d.Check(p); !errors.Is(err, errs.Forbidden) {
			t.Errorf("%q: %v", p, err)
		}
	}
	if err := d.Check(filepath.Join(home, ".claude", "projects", "x", "gone.jsonl")); !errors.Is(err, errs.NotFound) {
		t.Errorf("missing file: %v", err)
	}
}
