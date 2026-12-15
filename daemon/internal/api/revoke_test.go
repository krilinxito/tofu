package api

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
)

// After `tofu token rotate` (another process; only the file changes), open
// /pty and /events sockets close within 5 s, and the agent keeps running.
func TestRotateClosesWebSockets(t *testing.T) {
	e := newEnv(t)
	e.api.TokenRecheck = 50 * time.Millisecond
	bridgeEnded := make(chan error, 1)
	e.api.Attach = func(ctx context.Context, c *websocket.Conn, argv []string, cols, rows int) error {
		c.Write(ctx, websocket.MessageBinary, []byte("hello from pty"))
		<-ctx.Done() // like ptybridge.Serve: runs until told to stop
		bridgeEnded <- context.Cause(ctx)
		return nil
	}
	var c created
	e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "shell"}, &c)
	a := c.Session.Agents[0]

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pty, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/v1/sessions/"+c.Session.ID+"/agents/"+a.ID+"/pty",
		&websocket.DialOptions{Subprotocols: []string{auth.WSProtocol, auth.WSTokenPrefix + e.token}})
	if err != nil {
		t.Fatal(err)
	}
	defer pty.CloseNow()
	if _, b, err := pty.Read(ctx); err != nil || string(b) != "hello from pty" {
		t.Fatal(err, string(b))
	}
	events, _, err := dialEvents(e, e.token)
	if err != nil {
		t.Fatal(err)
	}
	defer events.CloseNow()
	if _, _, err := events.Read(ctx); err != nil { // the snapshot
		t.Fatal(err)
	}

	// Still open while the token is valid.
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-bridgeEnded:
		t.Fatal("bridge ended early:", err)
	default:
	}

	fresh, err := auth.NewStore(e.api.Auth.Path()).Rotate()
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute) // coarse file times
	os.Chtimes(e.api.Auth.Path(), future, future)
	start := time.Now()

	for name, conn := range map[string]*websocket.Conn{"pty": pty, "events": events} {
		var err error
		for err == nil {
			_, _, err = conn.Read(ctx)
		}
		if code := websocket.CloseStatus(err); code != websocket.StatusPolicyViolation {
			t.Errorf("%s: closed with %v (%v), want policy violation", name, code, err)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %v", d)
	}
	select {
	case cause := <-bridgeEnded:
		if cause != errRevoked {
			t.Fatal(cause)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the bridge kept running")
	}

	// The agent was not touched.
	if _, ok := e.fake.Get(a.MuxSession); !ok {
		t.Fatal("the agent's multiplexer session is gone")
	}
	// The new token works; the old one doesn't.
	old := e.token
	e.token = fresh
	if code := e.do(t, "GET", "/sessions", nil, nil); code != 200 {
		t.Fatal(code)
	}
	if _, res, err := dialEvents(e, old); err == nil || res.StatusCode != 401 {
		t.Fatal("old token still opens /events")
	}
}
