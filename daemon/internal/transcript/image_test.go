package transcript

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
)

var png, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

// agy's images are files whose path is in the transcript. Only those in the
// conversation's own folder may be read (S13).
func TestAgyImage(t *testing.T) {
	home := t.TempDir()
	brain := filepath.Join(home, "brain")
	put := func(data []byte, parts ...string) string {
		p := filepath.Join(append([]string{home}, parts...)...)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	get := func(file string) error {
		t.Helper()
		uri := file
		if !strings.Contains(uri, "://") {
			uri = "file:///" + strings.TrimPrefix(filepath.ToSlash(file), "/")
		}
		u, _ := json.Marshal(strings.TrimPrefix(uri, "plain://"))
		path := put([]byte(`{"type":"GENERIC","media":[{"mime_type":"image/png","uri":`+string(u)+`}]}`+"\n"),
			"brain", "c1", ".system_generated", "logs", "transcript_full.jsonl")
		mime, data, err := Dirs{brain}.Image(Source{Path: path, Kind: "agy"}, "0.0", 0)
		if err == nil && (mime != "image/png" || string(data) != string(png)) {
			t.Errorf("%s: %s, %d bytes", file, mime, len(data))
		}
		return err
	}
	for _, ok := range []string{
		put(png, "brain", "c1", ".system_generated", "logs", "media", "a b.png"),
		put(png, "brain", "c1", ".user_uploaded", "b.png"),
	} {
		if err := get(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	plain := func(p string) string { return "plain://" + filepath.ToSlash(p) } // a path instead of a URL
	if err := get(plain(filepath.Join(brain, "c1", ".user_uploaded", "b.png"))); err != nil {
		t.Errorf("plain path: %v", err)
	}
	c1 := filepath.Join(brain, "c1")
	for _, bad := range []string{
		put(png, "secret.png"), put(png, "brain", "c2", "a.png"), put(png, "brain", "c1-evil", "a.png"),
		c1 + "/../c2/a.png", c1 + "/media/../../../secret.png", c1,
		put([]byte("token=abc"), "brain", "c1", "notes.txt"),
		put([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "brain", "c1", "x.png"),
		filepath.Join(c1, "gone.png"), plain(filepath.Join(home, "secret.png")), plain(c1 + "/../../secret.png"), "plain:////server/share/a.png", "file://server/share/a.png", "https://example.com/a.png",
	} {
		if err := get(bad); !errors.Is(err, errs.Forbidden) && !errors.Is(err, errs.NotFound) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	link := filepath.Join(c1, "link.png")
	if os.Symlink(filepath.Join(home, "secret.png"), link) == nil {
		if err := get(link); err == nil {
			t.Error("followed a link out of the conversation")
		}
	}
	// A transcript that isn't deep enough below the folder has no conversation.
	up := put([]byte(`{"type":"GENERIC","media":[{"mime_type":"image/png","uri":"file:///`+strings.TrimPrefix(filepath.ToSlash(filepath.Join(home, "secret.png")), "/")+`"}]}`+"\n"), "brain", "c1", "t.jsonl")
	if _, _, err := (Dirs{brain}).Image(Source{Path: up, Kind: "agy"}, "0.0", 0); !errors.Is(err, errs.Forbidden) {
		t.Errorf("shallow transcript: %v", err)
	}
}

// ACP user images live under <cwd>/.tofu/attachments/ and must never allow
// escaping .tofu/attachments/ or following symlinks (AGENTS.md rule 5).
func TestACPAttachmentImage(t *testing.T) {
	acpDir := filepath.Join(t.TempDir(), "acp-transcripts")
	cwd := t.TempDir()
	attDir := filepath.Join(cwd, ".tofu", "attachments")
	os.MkdirAll(acpDir, 0o755)
	os.MkdirAll(attDir, 0o755)

	writeFile := func(p string, b []byte) string {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	goodImg := writeFile(filepath.Join(attDir, "shot-1234.png"), png)
	fakeSvg := writeFile(filepath.Join(attDir, "xss.png"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	nestedImg := writeFile(filepath.Join(attDir, "sub", "deep.png"), png)
	cwdImg := writeFile(filepath.Join(cwd, "secret.png"), png)
	outsideImg := writeFile(filepath.Join(t.TempDir(), "outside.png"), png)

	query := func(srcDir, imgPath string) (string, []byte, error) {
		t.Helper()
		rec := agent.ACPRecord{
			TofuACP:    1,
			At:         1000,
			Item:       &agent.Item{Kind: agent.ItemUser, Text: "look", Images: 1},
			ImagePaths: []string{imgPath},
		}
		raw, _ := json.Marshal(rec)
		tPath := writeFile(filepath.Join(srcDir, "ag1.jsonl"), append(raw, '\n'))
		return (Dirs{acpDir}).Image(Source{Path: tPath, Kind: "agy", Opts: agent.LineOpts{Cwd: cwd}}, "0.0", 0)
	}

	mime, data, err := query(acpDir, goodImg)
	if err != nil || mime != "image/png" || string(data) != string(png) {
		t.Fatalf("valid ACP attachment failed: mime=%q len=%d err=%v", mime, len(data), err)
	}

	for _, bad := range []string{
		fakeSvg,
		nestedImg,
		cwdImg,
		outsideImg,
		filepath.Join(attDir, "..", "secret.png"),
	} {
		if _, _, err := query(acpDir, bad); !errors.Is(err, errs.Forbidden) {
			t.Errorf("path %s should be forbidden, got %v", bad, err)
		}
	}

	// Missing attachment inside .tofu/attachments/ yields NotFound (404).
	if _, _, err := query(acpDir, filepath.Join(attDir, "pruned.png")); !errors.Is(err, errs.NotFound) {
		t.Errorf("pruned attachment should be NotFound, got %v", err)
	}

	// Symlink inside .tofu/attachments/ pointing outside or inside cwd must be refused.
	for _, target := range []string{outsideImg, cwdImg} {
		sym := filepath.Join(attDir, "sym-"+filepath.Base(target))
		if os.Symlink(target, sym) == nil {
			if _, _, err := query(acpDir, sym); !errors.Is(err, errs.Forbidden) {
				t.Errorf("symlink to %s should be forbidden, got %v", target, err)
			}
		}
	}

	// Untrusted transcript outside Dirs must be forbidden even if image path looks valid.
	if _, _, err := query(t.TempDir(), goodImg); !errors.Is(err, errs.Forbidden) {
		t.Errorf("untrusted transcript dir should be forbidden, got %v", err)
	}
}

func TestClaudeImage(t *testing.T) {
	first := user("hello")
	line := `{"type":"user","message":{"content":[{"type":"text","text":"look"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + base64.StdEncoding.EncodeToString(png) + `"}},` +
		`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]}}` + "\n"
	src := write(t, first+line+user("unfinished")[:20])
	p, err := After(src, 0)
	if err != nil || len(p.Items) != 2 || p.Items[1].Images != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	mime, data, err := Dirs{}.Image(src, p.Items[1].ID, 0)
	if err != nil || mime != "image/png" || string(data) != string(png) {
		t.Fatalf("%s %d %v", mime, len(data), err)
	}
	if _, _, err := (Dirs{}).Image(src, p.Items[1].ID, 1); !errors.Is(err, errs.Forbidden) {
		t.Errorf("text called an image: %v", err)
	}
	for _, id := range []string{"", "x", "0", "0.0", "0.5", "3.0", "-1.0", "999999.0", p.Items[1].ID + "9", "9999999999999999999999.0"} {
		if _, _, err := (Dirs{}).Image(src, id, 0); !errors.Is(err, errs.NotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestProgressFollows(t *testing.T) {
	steps := func(st string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{"todos":[{"content":"a","status":"` + st + `"}]}}]}}` + "\n"
	}
	var pr Progress
	src := write(t, "")
	state := func(content string) string {
		t.Helper()
		os.WriteFile(src.Path, []byte(content), 0o600)
		p, err := pr.Of(src)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Steps) == 0 {
			return ""
		}
		return p.Steps[0].State
	}
	one, two := steps("pending"), steps("completed")
	for _, c := range [][2]string{
		{"", ""}, {one + two[:50], "pending"}, {one + two, "completed"}, {one + two + user("thanks"), ""},
		{one, "pending"}, // the file was replaced
	} {
		if s := state(c[0]); s != c[1] {
			t.Errorf("%d bytes: %q, want %q", len(c[0]), s, c[1])
		}
	}
	if _, err := pr.Of(Source{Path: src.Path + "x", Kind: "claude"}); err == nil {
		t.Error("missing file")
	}
}
