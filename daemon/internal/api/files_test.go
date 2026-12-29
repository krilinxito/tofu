package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// project registers a folder with a few files and returns it and its API path.
func (e *env) project(t *testing.T) (root, at string) {
	t.Helper()
	root = filepath.Join(e.dir, "proj")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "a b.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(root, ".env"), []byte("KEY=s3cret\n"), 0o600)
	var p store.Project
	if c := e.do(t, "POST", "/projects", map[string]string{"root": root}, &p); c != 201 {
		t.Fatal(c)
	}
	return root, "/projects/" + p.ID
}

func (e *env) raw(t *testing.T, method, url, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+url, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestWriteFile(t *testing.T) {
	e := newEnv(t)
	root, at := e.project(t)
	u := "/api/v1" + at + "/file?path=a%20b.txt"
	h := map[string]string{"Authorization": "Bearer " + e.token}
	res, body := e.raw(t, "GET", u, "", h)
	if res.StatusCode != 200 || body != "hello" || res.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatal(res.StatusCode, body)
	}
	h["If-Match"] = res.Header.Get("ETag")
	if res, _ := e.raw(t, "PUT", u, "new", h); res.StatusCode != 200 || res.Header.Get("ETag") != files.ETag([]byte("new")) {
		t.Fatal(res.StatusCode)
	}
	if res, _ := e.raw(t, "PUT", u, "again", h); res.StatusCode != 409 {
		t.Fatal("stale:", res.StatusCode)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a b.txt")); string(b) != "new" {
		t.Fatalf("%q", b)
	}
	if res, _ := e.raw(t, "PUT", u, "x", map[string]string{"If-Match": "x"}); res.StatusCode != 401 {
		t.Fatal(res.StatusCode)
	}
	if res, _ := e.raw(t, "PUT", u, strings.Repeat("x", files.MaxEdit+1), h); res.StatusCode != 413 {
		t.Fatal(res.StatusCode)
	}
}

func TestSecretsAPI(t *testing.T) {
	e := newEnv(t)
	root, at := e.project(t)
	h := map[string]string{"Authorization": "Bearer " + e.token}
	res, body := e.raw(t, "GET", "/api/v1"+at+"/secrets?path=.env", "", h)
	var f files.SecretFile
	json.Unmarshal([]byte(body), &f)
	if res.StatusCode != 200 || strings.Contains(body, "s3cret") || len(f.Lines) != 1 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(res.StatusCode, body)
	}
	h["If-Match"] = f.ETag
	if res, body := e.raw(t, "POST", "/api/v1"+at+"/secrets/reveal?path=.env", `{"line":0}`, h); res.StatusCode != 200 || !strings.Contains(body, `"s3cret"`) {
		t.Fatal(res.StatusCode, body)
	}
	if res, body := e.raw(t, "PATCH", "/api/v1"+at+"/secrets?path=.env", `{"line":0,"value":"other"}`, h); res.StatusCode != 200 || strings.Contains(body, "other") {
		t.Fatal(res.StatusCode, body)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".env")); !bytes.Equal(b, []byte("KEY=other\n")) {
		t.Fatalf("%q", b)
	}
	if c := e.do(t, "GET", at+"/file?path=.env", nil, nil); c != 403 {
		t.Fatal("the plain file must stay closed", c)
	}
}

func TestLinks(t *testing.T) {
	e := newEnv(t)
	root, at := e.project(t)
	var l struct{ Path string }
	if c := e.do(t, "POST", at+"/file/link?path=a%20b.txt", nil, &l); c != 201 || !strings.HasSuffix(l.Path, "/a%20b.txt") {
		t.Fatal(c, l)
	}
	// No token needed, ranges work, and it is never a page that can run code.
	res, body := e.raw(t, "GET", l.Path, "", map[string]string{"Range": "bytes=1-2"})
	if res.StatusCode != 206 || body != "el" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal(res.StatusCode, body)
	}
	if res, _ := e.raw(t, "GET", l.Path+"?download=1", "", nil); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Fatal(res.Header)
	}
	for _, c := range []struct {
		name string
		hdr  map[string]string
		want int
	}{
		// Made with this computer's own token: it works only here (ADR 0019).
		{"owner from afar", map[string]string{"Tailscale-User-Login": "me@example.com", "X-Forwarded-For": "100.64.0.9"}, 404},
		{"another tailnet user", map[string]string{"Tailscale-User-Login": "other@example.com"}, 403},
		{"tagged device", map[string]string{"X-Forwarded-For": "100.64.0.9"}, 403},
		{"funnel", map[string]string{"Tailscale-Funnel-Request": "?1"}, 403},
	} {
		if res, _ := e.raw(t, "GET", l.Path, "", c.hdr); res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, res.StatusCode, c.want)
		}
	}
	if res, _ := e.raw(t, "GET", "/api/v1/open/nope/a.txt", "", nil); res.StatusCode != 404 {
		t.Fatal(res.StatusCode)
	}
	for _, p := range []string{".env", "src", "..%2Fx", "missing"} {
		if c := e.do(t, "POST", at+"/file/link?path="+p, nil, nil); c < 400 {
			t.Error(p, c)
		}
	}
	// The path is checked again on each use: here it became a secret's link.
	os.Remove(filepath.Join(root, "a b.txt"))
	if os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "a b.txt")) == nil {
		if res, body := e.raw(t, "GET", l.Path, "", nil); res.StatusCode != 403 || strings.Contains(body, "s3cret") {
			t.Fatal(res.StatusCode)
		}
	}
	os.WriteFile(filepath.Join(root, "c.txt"), []byte("c"), 0o644)
	e.do(t, "POST", at+"/file/link?path=c.txt", nil, &l)
	if _, err := auth.NewStore(filepath.Join(e.dir, "token")).Rotate(); err != nil {
		t.Fatal(err)
	}
	if res, _ := e.raw(t, "GET", l.Path, "", nil); res.StatusCode != 404 {
		t.Fatal("links must die with the token:", res.StatusCode)
	}
}

func TestWatchFiles(t *testing.T) {
	e := newEnv(t)
	root, at := e.project(t)
	conn, _, err := dialEvents(e, e.token)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	conn.Read(ctx) // the snapshot
	wsjson.Write(ctx, conn, map[string]any{"type": "watch", "project": strings.TrimPrefix(at, "/projects/"), "paths": []string{"", "src", "../x"}})
	time.Sleep(200 * time.Millisecond)
	os.WriteFile(filepath.Join(root, "src", "shot.png"), []byte("png"), 0o644)
	typ, b, err := conn.Read(ctx)
	if err != nil || typ != websocket.MessageText || !strings.Contains(string(b), `"type":"file.changed"`) || !strings.Contains(string(b), `"path":"src"`) {
		t.Fatalf("%s %v", b, err)
	}
}

func TestProjectChangesAndImageUpload(t *testing.T) {
	e := newEnv(t)
	root, at := e.project(t)
	projID := strings.TrimPrefix(at, "/projects/")

	// Starting a session captures the initial non-git baseline.
	var created struct {
		Session struct {
			ID     string `json:"id"`
			Agents []struct {
				ID string `json:"id"`
			} `json:"agents"`
		} `json:"session"`
	}
	if c := e.do(t, "POST", "/sessions", map[string]string{"project": projID, "agent": "claude"}, &created); c != 201 {
		t.Fatalf("create session: %d", c)
	}

	// Upload a tiny PNG image to the agent.
	tinyPNG := []byte{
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
	agentID := created.Session.Agents[0].ID
	imgURL := "/api/v1/sessions/" + created.Session.ID + "/agents/" + agentID + "/images"
	req, _ := http.NewRequest("POST", e.srv.URL+imgURL, bytes.NewReader(tinyPNG))
	req.Header.Set("Authorization", "Bearer "+e.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct {
		Path    string `json:"path"`
		Mention string `json:"mention"`
	}
	json.NewDecoder(res.Body).Decode(&up)
	res.Body.Close()
	if res.StatusCode != 201 || !strings.HasPrefix(up.Path, ".tofu/attachments/img-") || up.Mention != "@"+up.Path {
		t.Fatalf("upload: %d %+v", res.StatusCode, up)
	}

	// Add a real project file and check /changes (attachments stay ignored).
	os.WriteFile(filepath.Join(root, "src", "new.txt"), []byte("hi"), 0o644)
	var rep files.ChangesReport
	if c := e.do(t, "GET", at+"/changes", nil, &rep); c != 200 || rep.Source != "snapshot" {
		t.Fatalf("changes: %d %+v", c, rep)
	}
	foundNew, foundAtt := false, false
	for _, ch := range rep.Changes {
		if ch.Path == "src/new.txt" && ch.Status == "added" {
			foundNew = true
		}
		if strings.HasPrefix(ch.Path, ".tofu/attachments") {
			foundAtt = true
		}
	}
	if !foundNew || foundAtt {
		t.Fatalf("unexpected changes: %+v", rep.Changes)
	}

	// Resetting the baseline clears tracked snapshot changes.
	if c := e.do(t, "POST", at+"/changes/reset", nil, &rep); c != 200 || len(rep.Changes) != 0 {
		t.Fatalf("reset changes: %d %+v", c, rep)
	}
}

func TestProjectAttachmentUploadPathSafety(t *testing.T) {
	e := newEnv(t)
	root, at := e.project(t)

	// Valid text attachment uploaded before a session exists stays inside .tofu/attachments/.
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1"+at+"/attachments?name=notes.md", strings.NewReader("# Spec\nhello"))
	req.Header.Set("Authorization", "Bearer "+e.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct {
		Path    string `json:"path"`
		Mention string `json:"mention"`
	}
	json.NewDecoder(res.Body).Decode(&up)
	res.Body.Close()
	if res.StatusCode != 201 || !strings.HasPrefix(up.Path, ".tofu/attachments/notes-") || !strings.HasSuffix(up.Path, ".md") || up.Mention != "@"+up.Path {
		t.Fatalf("upload: %d %+v", res.StatusCode, up)
	}
	saved := filepath.Join(root, filepath.FromSlash(up.Path))
	rel, err := filepath.Rel(root, saved)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("attachment escaped project root: %s", saved)
	}

	// Traversal filename is sanitized into .tofu/attachments/ (never escapes project root).
	req2, _ := http.NewRequest("POST", e.srv.URL+"/api/v1"+at+"/attachments?name=../../evil.txt", strings.NewReader("safe"))
	req2.Header.Set("Authorization", "Bearer "+e.token)
	res2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	var up2 struct{ Path string }
	json.NewDecoder(res2.Body).Decode(&up2)
	res2.Body.Close()
	if res2.StatusCode != 201 || !strings.HasPrefix(up2.Path, ".tofu/attachments/") || strings.Contains(up2.Path, "..") {
		t.Fatalf("traversal upload: %d %+v", res2.StatusCode, up2)
	}

	// Unsupported executable extension is refused.
	req3, _ := http.NewRequest("POST", e.srv.URL+"/api/v1"+at+"/attachments?name=run.exe", strings.NewReader("MZ"))
	req3.Header.Set("Authorization", "Bearer "+e.token)
	res3, _ := http.DefaultClient.Do(req3)
	res3.Body.Close()
	if res3.StatusCode != 400 {
		t.Fatalf("expected 400 for .exe upload, got %d", res3.StatusCode)
	}
}
