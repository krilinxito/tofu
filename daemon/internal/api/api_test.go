package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

type env struct {
	srv      *httptest.Server
	token    string
	fake     *mux.Fake
	attached chan []string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.UpsertProject(context.Background(), store.Project{ID: "proj", Root: dir})
	f := mux.NewFake()
	as := auth.NewStore(filepath.Join(dir, "token"))
	tok, err := as.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	e := &env{token: tok, fake: f, attached: make(chan []string, 1)}
	s := &Server{
		Registry: session.New(session.Deps{Store: st, Mux: f, Commands: map[string]string{"claude": "claude", "shell": ""}}),
		Store:    st, Auth: as, OwnerLogin: "me@example.com",
		Device: DeviceInfo{Name: "pc", Mux: "fake"},
		Attach: func(ctx context.Context, c *websocket.Conn, argv []string, cols, rows int) error {
			e.attached <- argv
			c.Write(ctx, websocket.MessageBinary, []byte("hello from pty"))
			return c.Close(websocket.StatusNormalClosure, "")
		},
	}
	e.srv = httptest.NewServer(s.Handler())
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) do(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1"+path, rd)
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
	for _, p := range []string{"/api/v1/sessions", "/api/v1/device", "/api/v1/nope"} {
		res, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	// The debug page itself is public (it contains no data).
	res, _ := http.Get(e.srv.URL + "/")
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("index: %d", res.StatusCode)
	}
}

func TestSessionLifecycle(t *testing.T) {
	e := newEnv(t)
	var dev DeviceInfo
	if c := e.do(t, "GET", "/device", nil, &dev); c != 200 || dev.Name != "pc" || dev.OS == "" {
		t.Fatalf("device %d %+v", c, dev)
	}
	var created store.Session
	if c := e.do(t, "POST", "/sessions", map[string]string{"project": "proj", "agent": "claude", "title": "x"}, &created); c != 201 {
		t.Fatalf("create %d", c)
	}
	var list struct {
		Sessions  []store.Session     `json:"sessions"`
		Untracked []session.Untracked `json:"untracked"`
	}
	e.do(t, "GET", "/sessions?project=proj", nil, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].ID != created.ID || list.Untracked == nil {
		t.Fatalf("list %+v", list)
	}
	if c := e.do(t, "PATCH", "/sessions/"+created.ID, map[string]string{"title": "renamed"}, &created); c != 200 || created.Title != "renamed" {
		t.Fatalf("patch %d %+v", c, created)
	}
	if c := e.do(t, "POST", "/sessions/"+created.ID+"/input", map[string]any{"text": "hi", "submit": true}, nil); c != 204 {
		t.Fatalf("input %d", c)
	}
	if c := e.do(t, "POST", "/sessions/"+created.ID+"/keys", map[string]any{"keys": []string{"Escape"}}, nil); c != 204 {
		t.Fatalf("keys %d", c)
	}
	var errBody map[string]map[string]string
	if c := e.do(t, "POST", "/sessions/"+created.ID+"/keys", map[string]any{"keys": []string{"C-x"}}, &errBody); c != 400 || errBody["error"]["code"] != "bad_request" {
		t.Fatalf("bad key %d %v", c, errBody)
	}
	var scr map[string]string
	if c := e.do(t, "GET", "/sessions/"+created.ID+"/screen?lines=5", nil, &scr); c != 200 || !strings.Contains(scr["text"], "text:hi") {
		t.Fatalf("screen %d %v", c, scr)
	}
	if c := e.do(t, "DELETE", "/sessions/"+created.ID, nil, &created); c != 200 || created.State != "ended" {
		t.Fatalf("delete %d %+v", c, created)
	}
	if c := e.do(t, "POST", "/sessions/"+created.ID+"/input", map[string]any{"text": "hi"}, nil); c != 409 {
		t.Fatalf("input after end %d", c)
	}
	if c := e.do(t, "GET", "/sessions/01NOPE00000000000000000000", nil, nil); c != 404 {
		t.Fatalf("missing %d", c)
	}
	if c := e.do(t, "POST", "/sessions", map[string]string{"project": "nope", "agent": "claude"}, nil); c != 400 {
		t.Fatalf("bad project %d", c)
	}
}

func TestPTYWebSocket(t *testing.T) {
	e := newEnv(t)
	var s store.Session
	e.do(t, "POST", "/sessions", map[string]string{"project": "proj", "agent": "shell"}, &s)
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/api/v1/sessions/" + s.ID + "/pty"
	ctx := context.Background()

	// Wrong token in the subprotocol: rejected before upgrade.
	_, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"tofu", "tofu.token.bad"}})
	if err == nil || res == nil || res.StatusCode != 401 {
		t.Fatalf("bad token: %v", err)
	}

	// Cross-origin page with a valid token: rejected (CSRF-style attach).
	h := http.Header{"Origin": {"https://evil.example"}}
	_, res, err = websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"tofu", "tofu.token." + e.token}, HTTPHeader: h})
	if err == nil || res == nil || res.StatusCode != 403 {
		t.Fatalf("cross origin: %v", err)
	}

	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"tofu", "tofu.token." + e.token}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if c.Subprotocol() != "tofu" {
		t.Fatalf("subprotocol %q (the token must never be echoed)", c.Subprotocol())
	}
	argv := <-e.attached
	if argv[0] != "fake-attach" || argv[1] != s.MuxSession {
		t.Fatalf("argv %v", argv)
	}
	typ, data, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(data) != "hello from pty" {
		t.Fatalf("%v %q %v", typ, data, err)
	}
}
