package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSettings(t *testing.T) {
	e := newEnv(t)
	var s settingsView
	if c := e.do(t, "GET", "/settings", nil, &s); c != 200 || s.Notify.On || !s.Power.KeepAwake || s.Status.Awake {
		t.Fatalf("%d %+v", c, s)
	}
	if c := e.do(t, "POST", "/notify/test", nil, nil); c != 409 || len(e.sent.msgs) != 0 {
		t.Fatal("nothing is sent before the user turns it on", c)
	}
	on := map[string]any{"notify": map[string]any{"on": true}, "power": map[string]any{"keep_awake": false}}
	if c := e.do(t, "PATCH", "/settings", on, &s); c != 200 || !s.Notify.On || s.Notify.Topic == "" || s.Power.KeepAwake {
		t.Fatalf("%d %+v", c, s)
	}
	if c := e.do(t, "POST", "/notify/test", nil, nil); c != 204 || len(e.sent.msgs) != 1 {
		t.Fatal(c, e.sent.msgs)
	}
	e.sent.fail = errors.New("no route")
	if c := e.do(t, "POST", "/notify/test", nil, nil); c != 502 {
		t.Fatal(c)
	}
	if e.do(t, "GET", "/settings", nil, &s); s.Status.NotifyError != "no route" {
		t.Fatalf("%+v", s.Status)
	}
	if c := e.do(t, "PATCH", "/settings", map[string]any{"notify": map[string]any{"url": "file:///x"}}, nil); c != 400 {
		t.Fatal(c)
	}
}

// A client that says the user is there keeps their phone quiet (§14).
func TestPresence(t *testing.T) {
	e := newEnv(t)
	conn, _, err := dialEvents(e, e.token)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn.Read(ctx) // the snapshot
	for _, m := range []string{`not json`, `{"type":"other"}`} {
		conn.Write(ctx, websocket.MessageText, []byte(m))
	}
	time.Sleep(50 * time.Millisecond)
	if e.notifier.Present() {
		t.Fatal("only real use counts")
	}
	conn.Write(ctx, websocket.MessageText, []byte(`{"type":"active"}`))
	for !e.notifier.Present() {
		if ctx.Err() != nil {
			t.Fatal("not noticed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
