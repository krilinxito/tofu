package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/cron"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/notify"
	"github.com/krilinxito/tofu/daemon/internal/paired"
	"github.com/krilinxito/tofu/daemon/internal/power"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

type env struct {
	reg      *session.Registry
	srv      *httptest.Server
	token    string
	fake     *mux.Fake
	dir      string
	attached chan []string
	sent     *sender
	notifier *notify.Watcher
	api      *Server
}

type sender struct {
	msgs   []notify.Message
	pushed []notify.PushNote
	fail   error
}

func (s *sender) Send(_ context.Context, _ notify.Target, m notify.Message) error {
	s.msgs = append(s.msgs, m)
	return s.fail
}
func (s *sender) Clear(context.Context, notify.Target, string) error { return nil }
func (s *sender) Push(_ context.Context, _ notify.Phone, n notify.PushNote) error {
	s.pushed = append(s.pushed, n)
	return s.fail
}

type noSleep struct{}

func (noSleep) Hold() error    { return nil }
func (noSleep) Release() error { return nil }

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	pm := project.NewManager(st, filepath.Join(dir, "scratch"))
	if err := pm.Bootstrap(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	f := mux.NewFake()
	as := auth.NewStore(filepath.Join(dir, "token"))
	tok, err := as.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "home", "code", "app", ".git"), 0o755)
	os.MkdirAll(filepath.Join(dir, "home", ".claude"), 0o755)
	e := &env{token: tok, fake: f, dir: dir, attached: make(chan []string, 1)}
	set, err := settings.New(context.Background(), st, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = session.New(session.Deps{Store: st, Mux: f, Transcripts: transcript.Dirs{filepath.Join(dir, "logs")},
		FetchAgyUsage: func(context.Context) ([]byte, error) {
			return []byte(`{"command":{"data":{"groups":[{"buckets":[{"id":"gemini-weekly","remaining_fraction":0.28}]}]}}}`), nil
		},
		Commands: map[string]string{"claude": "claude", "agy": "agy", "shell": ""},
		Budget: func() store.Budget {
			b := set.Get().Budget
			return store.Budget{
				WarnPct:     b.WarnPct,
				StopPct:     b.StopPct,
				SubWarnPct:  b.SubWarnPct,
				WeekWarnPct: b.WeekWarnPct,
				WeekStopPct: b.WeekStopPct,
			}
		}})
	e.sent = &sender{}
	book, err := notify.NewBook(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	e.notifier = notify.New(notify.Deps{Settings: set.Get, Sender: e.sent, Phones: book.List, Forget: book.Forget})
	devs, err := paired.New(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	devs.OnRevoke = func(ctx context.Context, id string) { book.ForgetDevice(ctx, id) }
	s := &Server{
		Paired:   devs,
		Settings: set, Notifier: e.notifier, Phones: book, Power: power.NewKeeper(noSleep{}, set.Get, nil),
		Registry: e.reg,
		Projects: pm, Auth: as, OwnerLogin: "me@example.com",
		Device: DeviceInfo{Name: "pc", Mux: "fake"},
		Home:   filepath.Join(dir, "home"),
		Cron:   cron.New(st, e.reg, nil),
		Attach: func(ctx context.Context, c *websocket.Conn, argv []string, cols, rows int) error {
			e.attached <- argv
			c.Write(ctx, websocket.MessageBinary, []byte("hello from pty"))
			return c.Close(websocket.StatusNormalClosure, "")
		},
	}
	e.api = s
	e.srv = httptest.NewServer(s.Handler())
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) do(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1"+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+e.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func TestRequiresToken(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/v1/sessions", "/api/v1/projects", "/api/v1/device", "/api/v1/nope", "/api/v1/extensions",
		"/api/v1/extensions/claude/skill/x"} {
		res, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	res, _ := http.Get(e.srv.URL + "/")
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("index: %d", res.StatusCode)
	}
}

func TestProjects(t *testing.T) {
	e := newEnv(t)
	var list struct{ Projects []store.Project }
	e.do(t, "GET", "/projects", nil, &list)
	if len(list.Projects) != 1 || list.Projects[0].ID != project.ScratchSlug {
		t.Fatalf("%+v", list)
	}
	root := filepath.Join(e.dir, "My App")
	os.MkdirAll(root, 0o755)
	var p store.Project
	if c := e.do(t, "POST", "/projects", map[string]string{"root": root}, &p); c != 201 || p.ID != "my-app" {
		t.Fatalf("add %d %+v", c, p)
	}
	if c := e.do(t, "POST", "/projects", map[string]string{"root": "relative/path"}, nil); c != 400 {
		t.Fatalf("relative %d", c)
	}
	if c := e.do(t, "POST", "/projects", map[string]string{"root": `\\server\share`}, nil); c != 400 {
		t.Fatalf("unc %d", c)
	}
	if c := e.do(t, "DELETE", "/projects/scratch", nil, nil); c != 409 {
		t.Fatalf("delete builtin %d", c)
	}
	// Archiving puts a project away, Scratch too, and keeps it after a restart's bootstrap.
	if c := e.do(t, "PATCH", "/projects/scratch", map[string]bool{"archived": true}, &p); c != 200 || !p.Archived {
		t.Fatalf("archive %d %+v", c, p)
	}
	if c := e.do(t, "PATCH", "/projects/scratch", map[string]any{}, nil); c != 400 {
		t.Fatalf("empty patch %d", c)
	}
	if c := e.do(t, "PATCH", "/projects/nope", map[string]bool{"archived": true}, nil); c != 404 {
		t.Fatalf("archive missing %d", c)
	}
	e.do(t, "GET", "/projects", nil, &list)
	for _, x := range list.Projects {
		if x.Archived != (x.ID == project.ScratchSlug) {
			t.Fatalf("archived %+v", x)
		}
	}
	// Starting a session there brings it back.
	if c := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch"}, nil); c != 201 {
		t.Fatalf("session in archived project %d", c)
	}
	list.Projects = nil // archived:false is left out of the JSON
	e.do(t, "GET", "/projects", nil, &list)
	for _, x := range list.Projects {
		if x.Archived {
			t.Fatalf("not brought back: %+v", x)
		}
	}
	if c := e.do(t, "DELETE", "/projects/my-app", nil, nil); c != 204 {
		t.Fatalf("delete %d", c)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("folder must survive project removal")
	}
	if c := e.do(t, "DELETE", "/projects/my-app", nil, nil); c != 404 {
		t.Fatalf("delete again %d", c)
	}
}

type created struct {
	Session session.View `json:"session"`
}

// converse gives an agent a conversation: a transcript with a message in
// it, reported the way Claude's SessionStart hook does.
func converse(t *testing.T, e *env, agentID string) {
	t.Helper()
	conv := "00000000-0000-4000-8000-0000000000aa"
	path := filepath.Join(e.dir, "logs", conv+".jsonl")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(`{"type":"user","message":{"content":"hello"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"session_id": conv, "transcript_path": path, "hook_event_name": "SessionStart", "source": "startup"})
	req, _ := http.NewRequest("POST", e.srv.URL+"/internal/hook/claude", bytes.NewReader(body))
	req.Header.Set(HeaderAgent, agentID)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatalf("hook %d", res.StatusCode)
	}
}

func TestMixedSessionLifecycle(t *testing.T) {
	e := newEnv(t)
	var c created
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude", "title": "auth"}, &c); code != 201 {
		t.Fatalf("create %d %+v", code, c)
	}
	sid := c.Session.ID
	var agy store.Agent
	if code := e.do(t, "POST", "/sessions/"+sid+"/agents", map[string]string{"kind": "agy"}, &agy); code != 201 || agy.Kind != "agy" {
		t.Fatalf("add agent %d %+v", code, agy)
	}
	var v session.View
	e.do(t, "GET", "/sessions/"+sid, nil, &v)
	if len(v.Agents) != 2 || v.Title != "auth" || v.State != "starting" {
		t.Fatalf("view %+v", v)
	}
	var list struct {
		Sessions  []session.View      `json:"sessions"`
		Untracked []session.Untracked `json:"untracked"`
	}
	e.do(t, "GET", "/sessions?project=scratch", nil, &list)
	if len(list.Sessions) != 1 || len(list.Sessions[0].Agents) != 2 || list.Untracked == nil {
		t.Fatalf("list %+v", list)
	}
	claude := v.Agents[0]
	ap := "/sessions/" + sid + "/agents/" + claude.ID
	converse(t, e, claude.ID) // so the session is kept when it ends
	if code := e.do(t, "POST", ap+"/input", map[string]any{"text": "hi", "submit": true}, nil); code != 204 {
		t.Fatalf("input %d", code)
	}
	if code := e.do(t, "POST", ap+"/keys", map[string]any{"keys": []string{"Escape"}}, nil); code != 204 {
		t.Fatalf("keys %d", code)
	}
	var errBody map[string]map[string]string
	if code := e.do(t, "POST", ap+"/keys", map[string]any{"keys": []string{"C-x"}}, &errBody); code != 400 || errBody["error"]["code"] != "bad_request" {
		t.Fatalf("bad key %d %v", code, errBody)
	}
	var scr map[string]string
	if code := e.do(t, "GET", ap+"/screen?lines=5", nil, &scr); code != 200 || !strings.Contains(scr["text"], "text:hi") {
		t.Fatalf("screen %d %v", code, scr)
	}
	if code := e.do(t, "PATCH", "/sessions/"+sid, map[string]string{"title": "renamed"}, &v); code != 200 || v.Title != "renamed" {
		t.Fatalf("patch %d", code)
	}
	if code := e.do(t, "DELETE", "/sessions/"+sid, nil, nil); code != 409 {
		t.Fatalf("delete live %d", code)
	}
	var killed store.Agent
	if code := e.do(t, "DELETE", ap, nil, &killed); code != 200 || killed.State != "ended" {
		t.Fatalf("kill agent %d %+v", code, killed)
	}
	if code := e.do(t, "POST", ap+"/input", map[string]any{"text": "x"}, nil); code != 409 {
		t.Fatalf("input to ended agent %d", code)
	}
	if code := e.do(t, "POST", "/sessions/"+sid+"/end", nil, &v); code != 200 || v.State != "ended" {
		t.Fatalf("end %d %+v", code, v)
	}
	e.do(t, "GET", "/sessions", nil, &list)
	if len(list.Sessions) != 0 {
		t.Fatal("ended session listed without all=1")
	}
	e.do(t, "GET", "/sessions?all=1", nil, &list)
	if len(list.Sessions) != 1 {
		t.Fatal("history missing with all=1")
	}
	if code := e.do(t, "DELETE", "/sessions/"+sid, nil, nil); code != 204 {
		t.Fatalf("delete %d", code)
	}
	if code := e.do(t, "GET", "/sessions/"+sid, nil, nil); code != 404 {
		t.Fatalf("after delete %d", code)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "nope", "agent": "claude"}, nil); code != 400 {
		t.Fatalf("bad project %d", code)
	}
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "vim"}, nil); code != 400 {
		t.Fatalf("bad agent %d", code)
	}
	// A session whose first agent can't start is not kept.
	e.fake.Fail = context.DeadlineExceeded
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude"}, nil); code != 500 {
		t.Fatalf("failed agent %d", code)
	}
	e.fake.Fail = nil
	var list struct{ Sessions []session.View }
	if e.do(t, "GET", "/sessions?all=1", nil, &list); len(list.Sessions) != 0 {
		t.Fatalf("failed session kept: %+v", list.Sessions)
	}
	var c created
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude"}, &c); code != 201 {
		t.Fatalf("create %d", code)
	}
	if code := e.do(t, "GET", "/sessions/01NOPE00000000000000000000", nil, nil); code != 404 {
		t.Fatalf("missing %d", code)
	}
	if code := e.do(t, "GET", "/sessions/"+c.Session.ID+"/agents/zzzzzz", nil, nil); code != 404 {
		t.Fatalf("missing agent %d", code)
	}
}

func TestPTYWebSocket(t *testing.T) {
	e := newEnv(t)
	var c created
	e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "shell"}, &c)
	a := c.Session.Agents[0]
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/api/v1/sessions/" + c.Session.ID + "/agents/" + a.ID + "/pty"
	ctx := context.Background()

	_, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"tofu", "tofu.token.bad"}})
	if err == nil || res == nil || res.StatusCode != 401 {
		t.Fatalf("bad token: %v", err)
	}
	h := http.Header{"Origin": {"https://evil.example"}}
	_, res, err = websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"tofu", "tofu.token." + e.token}, HTTPHeader: h})
	if err == nil || res == nil || res.StatusCode != 403 {
		t.Fatalf("cross origin: %v", err)
	}
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"tofu", "tofu.token." + e.token}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if conn.Subprotocol() != "tofu" {
		t.Fatalf("subprotocol %q (the token must never be echoed)", conn.Subprotocol())
	}
	argv := <-e.attached
	if argv[0] != "fake-attach" || argv[1] != a.MuxSession {
		t.Fatalf("argv %v", argv)
	}
	typ, data, err := conn.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(data) != "hello from pty" {
		t.Fatalf("%v %q %v", typ, data, err)
	}
}

func TestFileEndpoints(t *testing.T) {
	e := newEnv(t)
	root := filepath.Join(e.dir, "proj")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(root, ".env"), []byte("TOKEN=x\n"), 0o644)
	var p store.Project
	e.do(t, "POST", "/projects", map[string]string{"root": root}, &p)

	var tree struct {
		Entries []struct {
			Name, Path, Type string
			Secret           bool
		}
	}
	if c := e.do(t, "GET", "/projects/"+p.ID+"/tree", nil, &tree); c != 200 || len(tree.Entries) != 2 || tree.Entries[0].Name != "src" || !tree.Entries[1].Secret {
		t.Fatalf("tree %d %+v", c, tree)
	}
	if c := e.do(t, "GET", "/projects/"+p.ID+"/tree?path=src", nil, &tree); c != 200 || tree.Entries[0].Path != "src/main.go" {
		t.Fatalf("subtree %d %+v", c, tree)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/projects/"+p.ID+"/file?path=src/main.go", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	res, _ := http.DefaultClient.Do(req)
	body := new(bytes.Buffer)
	body.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || body.String() != "package main\n" {
		t.Fatalf("file %d %q", res.StatusCode, body.String())
	}
	var errBody map[string]map[string]string
	if c := e.do(t, "GET", "/projects/"+p.ID+"/file?path=.env", nil, &errBody); c != 403 || errBody["error"]["code"] != "secret_file" {
		t.Fatalf("secret %d %v", c, errBody)
	}
	for _, bad := range []string{"../", "..%2F..%2Fwindows", "%2Fetc%2Fpasswd", "C:%2FWindows"} {
		if c := e.do(t, "GET", "/projects/"+p.ID+"/tree?path="+bad, nil, nil); c != 400 {
			t.Errorf("tree path %q: %d", bad, c)
		}
	}
	if c := e.do(t, "GET", "/projects/nope/tree", nil, nil); c != 404 {
		t.Fatalf("unknown project %d", c)
	}
}

func TestCrossOriginFromTailnet(t *testing.T) {
	e := newEnv(t)
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/sessions", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set("Origin", "https://laptop.tail0000.ts.net")
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Access-Control-Allow-Origin") != "https://laptop.tail0000.ts.net" {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	// Preflight passes without a token.
	pre, _ := http.NewRequest("OPTIONS", e.srv.URL+"/api/v1/sessions", nil)
	pre.Header.Set("Origin", "https://laptop.tail0000.ts.net")
	pre.Header.Set("Access-Control-Request-Method", "POST")
	pre.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
	res, _ = http.DefaultClient.Do(pre)
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatalf("preflight %d", res.StatusCode)
	}
	// WebSocket from a tailnet page is accepted.
	var c created
	e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "shell"}, &c)
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/api/v1/sessions/" + c.Session.ID + "/agents/" + c.Session.Agents[0].ID + "/pty"
	conn, _, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{
		Subprotocols: []string{"tofu", "tofu.token." + e.token},
		HTTPHeader:   http.Header{"Origin": {"https://laptop.tail0000.ts.net"}},
	})
	if err != nil {
		t.Fatalf("tailnet ws: %v", err)
	}
	conn.CloseNow()
}

func TestFolderPickerAndCreate(t *testing.T) {
	e := newEnv(t)
	home := filepath.Join(e.dir, "home")
	var l struct {
		Home string
		Path string
		Dirs []struct {
			Name, Path, Abs string
			Git             bool
		}
	}
	if c := e.do(t, "GET", "/fs/dirs", nil, &l); c != 200 || len(l.Dirs) != 1 || l.Dirs[0].Name != "code" {
		t.Fatalf("top %d %+v", c, l)
	}
	if c := e.do(t, "GET", "/fs/dirs?path=code", nil, &l); c != 200 || !l.Dirs[0].Git || l.Dirs[0].Abs != filepath.Join(home, "code", "app") {
		t.Fatalf("code %d %+v", c, l)
	}
	for _, bad := range []string{".claude", "..", "..%2F.."} {
		if c := e.do(t, "GET", "/fs/dirs?path="+bad, nil, nil); c != 403 && c != 400 {
			t.Errorf("dirs %q: %d", bad, c)
		}
	}

	var p store.Project
	if c := e.do(t, "POST", "/projects", map[string]any{"parent": filepath.Join(home, "code"), "name": "fresh"}, &p); c != 201 || p.Root != filepath.Join(home, "code", "fresh") {
		t.Fatalf("create %d %+v", c, p)
	}
	if c := e.do(t, "POST", "/projects", map[string]any{"parent": filepath.Join(home, "code"), "name": "fresh"}, nil); c != 409 {
		t.Fatalf("duplicate %d", c)
	}
	for _, parent := range []string{e.dir, filepath.Join(home, ".."), filepath.Join(home, ".claude"), "code"} {
		if c := e.do(t, "POST", "/projects", map[string]any{"parent": parent, "name": "x"}, nil); c != 403 && c != 400 {
			t.Errorf("parent %q: %d", parent, c)
		}
	}
	if _, err := os.Stat(filepath.Join(e.dir, "x")); err == nil {
		t.Fatal("created outside home")
	}
	if c := e.do(t, "POST", "/projects", map[string]any{"parent": home, "name": "a/b"}, nil); c != 400 {
		t.Fatalf("bad name %d", c)
	}
	// An existing folder anywhere can still be registered by path.
	if c := e.do(t, "POST", "/projects", map[string]string{"root": filepath.Join(home, "code", "app")}, &p); c != 201 || p.VCS != "git" {
		t.Fatalf("add existing %d %+v", c, p)
	}
}
