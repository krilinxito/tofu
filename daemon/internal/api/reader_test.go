package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// The images of a conversation and its progress, through the API.
func TestTranscriptImage(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.dir, "logs")
	os.MkdirAll(dir, 0o755)
	var c struct{ Session session.View }
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude"}, &c); code != 201 {
		t.Fatal(code)
	}
	a := c.Session.Agents[0]
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	path := filepath.Join(dir, "a.jsonl")
	os.WriteFile(path, []byte(`{"type":"attachment","attachment":{"type":"goal_status","met":false,"sentinel":true,"condition":"tests pass"}}`+"\n"+
		`{"type":"user","message":{"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+png+`"}}]}}`+"\n"), 0o600)
	e.reg.Observe(t.Context(), a.ID, "claude", time.Now(), agent.Batch{Conversation: "c1", Transcript: path, Switch: true, Events: []agent.Event{{Type: agent.Registered}}})

	ap := "/sessions/" + c.Session.ID + "/agents/" + a.ID + "/transcript"
	var page session.TranscriptPage
	if code := e.do(t, "GET", ap, nil, &page); code != 200 || len(page.Items) != 1 || page.Items[0].Images != 1 || page.Progress == nil || page.Progress.Goal.Text != "tests pass" {
		t.Fatalf("%d %+v", code, page)
	}
	var older session.TranscriptPage
	if e.do(t, "GET", ap+"?conversation=c1&before=1", nil, &older); older.Progress != nil {
		t.Errorf("an older page has the progress: %+v", older)
	}
	for q, want := range map[string]int{
		"conversation=c1&item=" + page.Items[0].ID:          200,
		"conversation=c1&n=1&item=" + page.Items[0].ID:      404,
		"conversation=old&item=" + page.Items[0].ID:         404,
		"conversation=c1&item=../../x":                      404,
		"conversation=c1&sub=nope&item=" + page.Items[0].ID: 404,
	} {
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1"+ap+"/image?"+q, nil)
		req.Header.Set("Authorization", "Bearer "+e.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", q, res.StatusCode, want)
		}
		if want == 200 && (res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox")) {
			t.Errorf("%v", res.Header)
		}
	}
}
