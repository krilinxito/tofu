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

	// Multi-id wait endpoint returns results array.
	res, err = internal("GET", "/internal/team/wait?ids="+h.ID+"&any=1&timeout=1", nil, key)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("wait many: %v %d", err, res.StatusCode)
	}
	var wm struct {
		Results []session.WaitResult `json:"results"`
	}
	json.NewDecoder(res.Body).Decode(&wm)
	res.Body.Close()
	if len(wm.Results) != 1 || wm.Results[0].Handoff.ID != h.ID {
		t.Fatalf("wait many body: %+v", wm)
	}

	// Clear endpoint rejects busy agent with 409.
	res, err = internal("POST", "/internal/team/clear", map[string]string{"agent": ok.To}, key)
	if err != nil || res.StatusCode != 409 {
		t.Fatalf("clear busy: %v %d", err, res.StatusCode)
	}
	res.Body.Close()

	// Cancel endpoint cancels an open handoff and returns 200 with canceled state.
	res, err = internal("POST", "/internal/team/cancel", map[string]string{"id": h.ID}, key)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("cancel: %v %d", err, res.StatusCode)
	}
	var canceled session.Handoff
	json.NewDecoder(res.Body).Decode(&canceled)
	res.Body.Close()
	if canceled.State != session.HandCanceled {
		t.Fatalf("cancel state: %+v", canceled)
	}

	// Diff on a non-git project falls back to snapshot summary (200 OK).
	res, err = internal("GET", "/internal/team/diff?target="+h.ID, nil, key)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("diff non-git snapshot: %v %d", err, res.StatusCode)
	}
	var snapDiff struct {
		Base string `json:"base"`
	}
	json.NewDecoder(res.Body).Decode(&snapDiff)
	res.Body.Close()
	if snapDiff.Base != "snapshot" {
		t.Fatalf("expected snapshot diff fallback, got %+v", snapDiff)
	}

	// Shared board notes: agent pins via /internal/team/note, user pins & deletes via /api/v1.
	res, err = internal("POST", "/internal/team/note", map[string]string{"text": "EquipSword(slot: number)"}, key)
	if err != nil || res.StatusCode != 201 {
		t.Fatalf("team note add: %v %d", err, res.StatusCode)
	}
	var note store.TeamNote
	json.NewDecoder(res.Body).Decode(&note)
	res.Body.Close()
	if note.By != "orchestrator" || note.ID == "" {
		t.Fatalf("team note: %+v", note)
	}
	var userNote store.TeamNote
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/notes", map[string]string{"text": "Low poly style"}, &userNote); code != 201 || userNote.By != "user" {
		t.Fatalf("user note: %d %+v", code, userNote)
	}
	if code := e.do(t, "DELETE", "/sessions/"+created.Session.ID+"/notes/"+userNote.ID, nil, nil); code != 204 {
		t.Fatalf("user note delete: %d", code)
	}
	res, err = internal("DELETE", "/internal/team/note/"+note.ID, nil, key)
	if err != nil || res.StatusCode != 204 {
		t.Fatalf("team note delete: %v %d", err, res.StatusCode)
	}
	res.Body.Close()

	// Soft pause / resume via API.
	var pausedView session.View
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/team/pause", map[string]any{"paused": true}, &pausedView); code != 200 || pausedView.Team == nil || !pausedView.Team.Paused {
		t.Fatalf("pause team: %d %+v", code, pausedView.Team)
	}
	res, err = internal("POST", "/internal/team/ask", map[string]string{"to": "reviewer", "text": "Queued while paused"}, key)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("ask while paused: %v %d", err, res.StatusCode)
	}
	var ph session.Handoff
	json.NewDecoder(res.Body).Decode(&ph)
	res.Body.Close()
	if ph.State != session.HandPaused {
		t.Fatalf("expected HandPaused, got %+v", ph)
	}
	var resumedView session.View
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/team/pause", map[string]any{"paused": false}, &resumedView); code != 200 || resumedView.Team == nil || resumedView.Team.Paused {
		t.Fatalf("resume team: %d %+v", code, resumedView.Team)
	}
}
