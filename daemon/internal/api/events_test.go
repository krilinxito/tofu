package api

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

func report(t *testing.T, e *env, path, agentID, file string, hdr map[string]string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "samples", filepath.FromSlash(file)))
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", e.srv.URL+path, bytes.NewReader(b))
	if agentID != "" {
		req.Header.Set(HeaderAgent, agentID)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func dialEvents(e *env, token string) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/v1/events",
		&websocket.DialOptions{Subprotocols: []string{auth.WSProtocol, auth.WSTokenPrefix + token}})
}

func TestEventsStream(t *testing.T) {
	e := newEnv(t)
	if _, res, err := dialEvents(e, "wrong"); err == nil || res.StatusCode != 401 {
		t.Fatal("events must need the token")
	}
	var created struct{ Session session.View }
	e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude"}, &created)
	id, agentID := created.Session.ID, created.Session.Agents[0].ID

	conn, _, err := dialEvents(e, e.token)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	next := func() session.Event {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var ev session.Event
		if err := wsjson.Read(ctx, conn, &ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	if ev := next(); ev.Type != session.EventSnapshot || len(ev.Sessions) != 1 || ev.Sessions[0].ID != id {
		t.Fatalf("%+v", ev)
	}
	for _, step := range []struct{ file, state string }{
		{"claude/UserPromptSubmit.json", "working"},
		{"claude/PermissionRequest.json", "needs_input"},
		{"claude/PostToolUse.json", "working"},
		{"claude/Stop.json", "idle"},
	} {
		if c := report(t, e, "/internal/hook/claude", agentID, step.file, nil); c != 204 {
			t.Fatal(step.file, c)
		}
		if ev := next(); ev.Session == nil || ev.Session.State != step.state {
			t.Fatalf("%s: %+v", step.file, ev)
		}
	}
	var v session.View
	if c := e.do(t, "POST", "/sessions/"+id+"/seen", nil, &v); c != 200 || v.Agents[0].Attention {
		t.Fatal(c, v)
	}
	if ev := next(); ev.Session.Agents[0].Attention {
		t.Fatalf("%+v", ev)
	}
}

// A quiet stream still says the device is there, so clients can tell a
// computer that went away from one with nothing to report.
func TestEventsPing(t *testing.T) {
	old := eventPing
	eventPing = 50 * time.Millisecond
	defer func() { eventPing = old }()
	e := newEnv(t)
	conn, _, err := dialEvents(e, e.token)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for { // reading also answers the WebSocket pings
		var ev session.Event
		if err := wsjson.Read(ctx, conn, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == "ping" {
			return
		}
	}
}

func TestInternalIsLoopbackOnly(t *testing.T) {
	e := newEnv(t)
	const f = "claude/Stop.json"
	for _, c := range []struct {
		name, path, agent string
		hdr               map[string]string
		want              int
	}{
		{"tailnet user", "/internal/hook/claude", "X", map[string]string{"Tailscale-User-Login": "me@example.com"}, 403},
		{"tagged tailnet device", "/internal/hook/claude", "X", map[string]string{"X-Forwarded-For": "100.64.0.9"}, 403},
		{"web page", "/internal/hook/claude", "X", map[string]string{"Origin": "http://localhost:3000"}, 403},
		{"token doesn't help", "/internal/hook/claude", "X", map[string]string{"X-Forwarded-Host": "pc.ts.net", "Authorization": "Bearer " + e.token}, 403},
		{"no agent id", "/internal/hook/claude", "", nil, 400},
		{"no adapter", "/internal/hook/shell", "X", nil, 400},
		{"unknown agent is ignored", "/internal/statusline/claude", "X", nil, 204},
	} {
		if got := report(t, e, c.path, c.agent, f, c.hdr); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
