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

	// The budget changes while the agent runs (both 5h and weekly).
	path := "/sessions/" + c.Session.ID + "/agents/" + a.ID
	var got store.Agent
	if code := e.do(t, "PATCH", path, map[string]any{"stop_pct": 50, "week_warn_pct": 12, "week_stop_pct": 25, "task": "sign in"}, &got); code != 200 ||
		got.Budget.StopPct != 50 || got.Budget.WeekWarnPct != 12 || got.Budget.WeekStopPct != 25 || !got.Budget.Custom || got.Task != "sign in" {
		t.Fatalf("patch: %d %+v", code, got)
	}
	if code := e.do(t, "PATCH", path, map[string]any{"warn_pct": -1}, nil); code != 400 {
		t.Fatalf("negative: %d", code)
	}
	if code := e.do(t, "PATCH", path, map[string]any{"week_stop_pct": -1}, nil); code != 400 {
		t.Fatalf("negative week: %d", code)
	}
	// The defaults change in Settings (both 5h and weekly).
	e.do(t, "PATCH", "/settings", map[string]any{"budget": map[string]any{"warn_pct": 20, "week_warn_pct": 8, "week_stop_pct": 18}}, nil)
	var rep session.Report
	if code := e.do(t, "GET", "/usage", nil, &rep); code != 200 || len(rep.Running) != 1 || rep.Budget.WarnPct != 20 ||
		rep.Budget.WeekWarnPct != 8 || rep.Budget.WeekStopPct != 18 ||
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

func TestV31TriageCatchUpAndAuditEndpoints(t *testing.T) {
	e := newEnv(t)
	var c created
	if code := e.do(t, "POST", "/sessions", map[string]string{"project": "scratch", "agent": "claude", "title": "Triage API"}, &c); code != 201 {
		t.Fatalf("create session: %d", code)
	}

	// PATCH /sessions/{s} triage fields.
	var patched session.View
	if code := e.do(t, "PATCH", "/sessions/"+c.Session.ID, map[string]any{
		"pinned":        true,
		"snoozed_until": 1999999999,
	}, &patched); code != 200 || !patched.Pinned || patched.SnoozedUntil != 1999999999 {
		t.Fatalf("patch triage: %d %+v", code, patched)
	}
	var settledView session.View
	if code := e.do(t, "PATCH", "/sessions/"+c.Session.ID, map[string]any{"settled": true}, &settledView); code != 200 || !settledView.Settled || settledView.SnoozedUntil != 0 {
		t.Fatalf("patch settle: %d %+v", code, settledView)
	}

	// GET /sessions/{s}/catchup.
	var cu session.CatchUp
	if code := e.do(t, "GET", "/sessions/"+c.Session.ID+"/catchup", nil, &cu); code != 200 || cu.SessionID != c.Session.ID || cu.Title != "Triage API" {
		t.Fatalf("catchup: %d %+v", code, cu)
	}

	// GET /usage/audit.
	var audit struct {
		Days          int `json:"days"`
		TotalSessions int `json:"total_sessions"`
	}
	if code := e.do(t, "GET", "/usage/audit?days=90&project=scratch", nil, &audit); code != 200 || audit.Days != 90 {
		t.Fatalf("audit: %d %+v", code, audit)
	}
}

func TestUsageRefreshReadsAntigravity(t *testing.T) {
	e := newEnv(t)
	var rep session.Report
	if code := e.do(t, "POST", "/usage/refresh", nil, &rep); code != 200 || len(rep.Windows) != 1 {
		t.Fatalf("refresh: %d %+v", code, rep.Windows)
	}
	if w := rep.Windows[0]; w.Pool != "agy-gemini" || w.Used < 71 || w.Used > 73 || w.Unknown {
		t.Fatalf("window: %+v", w)
	}
}
