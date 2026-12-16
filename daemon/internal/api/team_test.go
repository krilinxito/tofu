package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// An orchestra over HTTP: the session is created with a team, its
// orchestrator hands out a task through /internal/team, and the user
// approves a handoff to Claude with the token.
func TestTeamRoutes(t *testing.T) {
	e := newEnv(t)
	e.api.Models = func(_ context.Context, kind string) ([]Model, error) {
		return []Model{{ID: kind + "-1", Name: "One"}}, nil
	}
	var got struct{ Models []Model }
	if code := e.do(t, "GET", "/models/agy", nil, &got); code != 200 || len(got.Models) != 1 || got.Models[0].ID != "agy-1" {
		t.Fatalf("models: %d %+v", code, got)
	}
	var created struct{ Session session.View }
	team := store.Team{Members: []store.Member{
		{Role: "orchestrator", Kind: "agy", Model: "gemini-4-neon-high"},
		{Role: "reviewer", Kind: "claude", Model: "opus"},
	}}
	if code := e.do(t, "POST", "/sessions", map[string]any{"project": "scratch", "team": team, "task": "Ship it"}, &created); code != 201 {
		t.Fatalf("create: %d", code)
	}
	o := created.Session.Agents[0]
	p, _ := e.fake.Get(o.MuxSession)
	key := p.Opts.Env["TOFU_TEAM_KEY"]

	internal := func(method, path string, body any, key string) (*http.Response, error) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(b))
		req.Header.Set(HeaderAgent, o.ID)
		req.Header.Set(HeaderKey, key)
		return http.DefaultClient.Do(req)
	}
	if res, _ := internal("GET", "/internal/team", nil, "wrong"); res.StatusCode != 403 {
		t.Fatalf("wrong key: %d", res.StatusCode)
	}
	res, err := internal("POST", "/internal/team/ask", map[string]string{"to": "reviewer", "text": "Review the plan"}, key)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("ask: %v %d", err, res.StatusCode)
	}
	var h session.Handoff
	json.NewDecoder(res.Body).Decode(&h)
	res.Body.Close()
	if h.State != session.HandApproval {
		t.Fatalf("%+v", h)
	}
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/handoffs/"+h.ID, map[string]any{}, nil); code != 400 {
		t.Fatalf("no approve: %d", code)
	}
	var ok session.Handoff
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/handoffs/"+h.ID, map[string]any{"approve": true}, &ok); code != 200 || ok.State != session.HandStarting {
		t.Fatalf("approve: %d %+v", code, ok)
	}
	res, _ = internal("GET", "/internal/team/wait?id="+h.ID+"&timeout=1", nil, key)
	var w struct{ Handoff session.Handoff }
	json.NewDecoder(res.Body).Decode(&w)
	res.Body.Close()
	if res.StatusCode != 200 || w.Handoff.ID != h.ID {
		t.Fatalf("wait: %d %+v", res.StatusCode, w)
	}
	// Without a token, the user's side is closed.
	if res, _ := http.Post(e.srv.URL+"/api/v1/sessions/"+created.Session.ID+"/handoffs/"+h.ID, "application/json", nil); res.StatusCode != 401 {
		t.Fatalf("approve without token: %d", res.StatusCode)
	}
}
