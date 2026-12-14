package api

import (
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

func TestReaderEndpoints(t *testing.T) {
	e := newEnv(t)
	var c struct{ Session session.View }
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude"}, &c); code != 201 {
		t.Fatal(code)
	}
	a := c.Session.Agents[0]
	ap := "/sessions/" + c.Session.ID + "/agents/" + a.ID

	var page session.TranscriptPage
	if code := e.do(t, "GET", ap+"/transcript?after=oops&limit=-3&wait=-1", nil, &page); code != 200 || page.Items == nil {
		t.Fatalf("%d %+v", code, page)
	}
	if code := e.do(t, "GET", ap+"/transcript?sub=nope", nil, nil); code != 404 {
		t.Fatal(code)
	}

	var got struct{ Prompt *agent.Prompt }
	if code := e.do(t, "GET", ap+"/prompt", nil, &got); code != 200 || got.Prompt != nil {
		t.Fatalf("%d %+v", code, got)
	}
	e.fake.Draw(a.MuxSession, func(in []string) string {
		if len(in) > 0 {
			return "done"
		}
		return strings.Repeat("─", 40) + "\n Go?\n ❯ 1. Yes\n   2. No\n\n enter to select · esc to cancel"
	})
	if code := e.do(t, "GET", ap+"/prompt", nil, &got); code != 200 || got.Prompt == nil || got.Prompt.Title != "Go?" {
		t.Fatalf("%d %+v", code, got)
	}
	if code := e.do(t, "POST", ap+"/input", map[string]any{"text": "hi", "submit": true}, nil); code != 409 {
		t.Fatalf("message into a dialog: %d", code)
	}
	if code := e.do(t, "POST", ap+"/prompt", map[string]any{"id": "stale", "option": 0}, nil); code != 409 {
		t.Fatal(code)
	}
	if code := e.do(t, "POST", ap+"/prompt", map[string]any{"id": got.Prompt.ID, "option": 0}, nil); code != 200 {
		t.Fatal(code)
	}
	if code := e.do(t, "POST", ap+"/resume", nil, nil); code != 409 {
		t.Fatalf("resume a running agent: %d", code)
	}
}
