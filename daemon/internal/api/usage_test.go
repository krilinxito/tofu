package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestUsageAndBudgetEndpoints(t *testing.T) {
	e := newEnv(t)
	var c created
	e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude", "title": "auth"}, &c)
	a := c.Session.Agents[0]
	if a.Budget.StopPct != 30 || a.Budget.WarnPct != 15 || a.Budget.SubWarnPct != 5 {
		t.Fatalf("default budget: %+v", a.Budget)
	}

	// The budget changes while the agent runs.
	path := "/sessions/" + c.Session.ID + "/agents/" + a.ID
	var got store.Agent
	if code := e.do(t, "PATCH", path, map[string]any{"stop_pct": 50, "task": "sign in"}, &got); code != 200 ||
		got.Budget.StopPct != 50 || !got.Budget.Custom || got.Task != "sign in" {
		t.Fatalf("patch: %d %+v", code, got)
	}
	if code := e.do(t, "PATCH", path, map[string]any{"warn_pct": -1}, nil); code != 400 {
		t.Fatalf("negative: %d", code)
	}
	// The defaults change in Settings.
	e.do(t, "PATCH", "/settings", map[string]any{"budget": map[string]any{"warn_pct": 20}}, nil)
	var rep session.Report
	if code := e.do(t, "GET", "/usage", nil, &rep); code != 200 || len(rep.Running) != 1 || rep.Budget.WarnPct != 20 ||
		rep.Running[0].Title != "sign in" || rep.Running[0].Agent.Budget.WarnPct != 20 {
		t.Fatalf("usage: %d %+v", code, rep)
	}
	if code := e.do(t, "PATCH", "/settings", map[string]any{"budget": map[string]any{"stop_pct": 5000}}, nil); code != 400 {
		t.Fatalf("huge default: %d", code)
	}

	// An agent asks through /internal, which needs no token but only answers this device.
	req, _ := http.NewRequest("GET", e.srv.URL+"/internal/usage", nil)
	req.Header.Set(HeaderAgent, a.ID)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rep = session.Report{}
	json.NewDecoder(res.Body).Decode(&rep)
	res.Body.Close()
	if res.StatusCode != 200 || rep.Self != a.ID {
		t.Fatalf("internal usage: %d %+v", res.StatusCode, rep)
	}
	req.Header.Set("X-Forwarded-For", "100.64.0.9")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 403 {
		t.Fatalf("through a proxy: %d", res.StatusCode)
	}
	req, _ = http.NewRequest("GET", e.srv.URL+"/internal/usage", nil)
	req.Header.Set(HeaderAgent, "NOPE")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 404 {
		t.Fatalf("unknown agent: %d", res.StatusCode)
	}
	if res, _ := http.Get(e.srv.URL + "/api/v1/usage"); res.StatusCode != 401 {
		t.Fatalf("usage without token: %d", res.StatusCode)
	}

	// Worktrees: the scratch project isn't a git repository.
	if code := e.do(t, "POST", "/projects/scratch/worktrees", map[string]string{"name": "x"}, nil); code != 409 {
		t.Fatalf("worktree outside git: %d", code)
	}
	if code := e.do(t, "POST", "/projects/scratch/worktrees", map[string]string{"name": "../x"}, nil); code != 400 {
		t.Fatalf("bad worktree name: %d", code)
	}
	if code := e.do(t, "DELETE", "/projects/nope/worktrees/x", nil, nil); code != 404 {
		t.Fatalf("worktree of no project: %d", code)
	}
	if code := e.do(t, "POST", "/sessions/"+c.Session.ID+"/agents", map[string]any{"kind": "claude", "worktree": "A/B"}, nil); code != 400 {
		t.Fatalf("agent with a bad worktree: %d", code)
	}
}
