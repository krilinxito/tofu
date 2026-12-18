package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestCronsAndRecipesAPI(t *testing.T) {
	e := newEnv(t)

	// Create cron
	var created struct{ Cron store.Cron }
	if code := e.do(t, "POST", "/crons", map[string]any{
		"name": "Nightly audit", "project": "scratch", "schedule": "0 3 * * *",
		"enabled": true, "kind": "claude", "prompt": "Audit tests",
	}, &created); code != http.StatusCreated || created.Cron.ID == "" {
		t.Fatalf("create cron: code=%d %+v", code, created)
	}

	// List crons
	var listed struct{ Crons []store.Cron }
	if code := e.do(t, "GET", "/crons", nil, &listed); code != http.StatusOK || len(listed.Crons) != 1 {
		t.Fatalf("list crons: code=%d %+v", code, listed)
	}

	// Trigger now
	var ran struct{ Run store.CronRun }
	if code := e.do(t, "POST", "/crons/"+created.Cron.ID+"/run", nil, &ran); code != http.StatusOK || ran.Run.SessionID == "" {
		t.Fatalf("run cron: code=%d %+v", code, ran)
	}

	// Runs history
	var hist struct{ Runs []store.CronRun }
	if code := e.do(t, "GET", "/crons/"+created.Cron.ID+"/runs", nil, &hist); code != http.StatusOK || len(hist.Runs) != 1 {
		t.Fatalf("list runs: code=%d %+v", code, hist)
	}

	// Delete cron
	if code := e.do(t, "DELETE", "/crons/"+created.Cron.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete cron: %d", code)
	}

	// Recipes CRUD
	var rec struct{ Recipe store.Recipe }
	if code := e.do(t, "POST", "/recipes", map[string]any{
		"name": "Quick review", "kind": "agy", "prompt": "Review diff",
	}, &rec); code != http.StatusCreated || rec.Recipe.ID == "" {
		t.Fatalf("create recipe: code=%d %+v", code, rec)
	}
	var recs struct{ Recipes []store.Recipe }
	if code := e.do(t, "GET", "/recipes", nil, &recs); code != http.StatusOK || len(recs.Recipes) != 1 {
		t.Fatalf("list recipes: code=%d %+v", code, recs)
	}
	if code := e.do(t, "DELETE", "/recipes/"+rec.Recipe.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete recipe: %d", code)
	}
}

func TestResourcesAndTransferAPI(t *testing.T) {
	e := newEnv(t)

	// Device resources
	var res map[string]any
	if code := e.do(t, "GET", "/device/resources", nil, &res); code != http.StatusOK || res["updated_at"] == nil {
		t.Fatalf("resources: code=%d %+v", code, res)
	}

	// Invalid WOL MAC refused
	if code := e.do(t, "POST", "/wol", map[string]string{"mac": "not-a-mac"}, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid wol: %d", code)
	}

	// Create source project files + a secret .env that must be excluded.
	srcRoot := filepath.Join(e.dir, "scratch")
	os.WriteFile(filepath.Join(srcRoot, "hello.txt"), []byte("hi"), 0o644)
	os.WriteFile(filepath.Join(srcRoot, ".env"), []byte("TOKEN=secret"), 0o644)

	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/projects/scratch/bundle", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bundle status = %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Tofu-Skipped-Secrets") != "1" {
		t.Fatalf("skipped secrets header = %q, want 1", resp.Header.Get("X-Tofu-Skipped-Secrets"))
	}
	archive, _ := io.ReadAll(resp.Body)

	// Import into a safe folder inside Home.
	impReq, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/projects/import?folder=transferred-proj&name=Transferred", bytes.NewReader(archive))
	impReq.Header.Set("Authorization", "Bearer "+e.token)
	impResp, err := http.DefaultClient.Do(impReq)
	if err != nil {
		t.Fatal(err)
	}
	defer impResp.Body.Close()
	if impResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(impResp.Body)
		t.Fatalf("import status = %d: %s", impResp.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(e.api.Home, "transferred-proj", ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env should never be transferred")
	}
	if b, err := os.ReadFile(filepath.Join(e.api.Home, "transferred-proj", "hello.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("transferred hello.txt: %q %v", b, err)
	}

	// Path traversal on import is refused.
	badReq, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/projects/import?folder=../escape", bytes.NewReader(archive))
	badReq.Header.Set("Authorization", "Bearer "+e.token)
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	defer badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal import status = %d, want 400", badResp.StatusCode)
	}
}

func TestRelayHandoffAPI(t *testing.T) {
	e := newEnv(t)
	var created struct{ Session session.View }
	if code := e.do(t, "POST", "/sessions", map[string]any{
		"project": "scratch",
		"team": store.Team{Members: []store.Member{
			{Role: "orchestrator", Kind: "claude"},
			{Role: "render", Kind: "agy", Device: "pc-gpu"},
		}},
	}, &created); code != http.StatusCreated {
		t.Fatalf("create team: %d", code)
	}
	orch := created.Session.Agents[0]
	p, _ := e.fake.Get(orch.MuxSession)
	key := p.Opts.Env["TOFU_TEAM_KEY"]

	// Orchestrator asks remote role.
	req, _ := http.NewRequest("POST", e.srv.URL+"/internal/team/ask", bytes.NewBufferString(`{"to":"render","text":"Render scene"}`))
	req.Header.Set(HeaderAgent, orch.ID)
	req.Header.Set(HeaderKey, key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var h session.Handoff
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ask status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h.State != session.HandRemote || h.Device != "pc-gpu" {
		t.Fatalf("expected remote handoff: %+v", h)
	}

	// Client relays working -> done with reply.
	var updated session.Handoff
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/handoffs/"+h.ID+"/relay", map[string]any{
		"state": session.HandWorking, "remote_session": "S-REMOTE", "remote_agent": "A-REMOTE",
	}, &updated); code != http.StatusOK || updated.State != session.HandWorking || updated.RemoteSession != "S-REMOTE" {
		t.Fatalf("relay working: code=%d %+v", code, updated)
	}
	if code := e.do(t, "POST", "/sessions/"+created.Session.ID+"/handoffs/"+h.ID+"/relay", map[string]any{
		"state": session.HandDone, "reply": "Rendered frame.png",
	}, &updated); code != http.StatusOK || updated.State != session.HandDone || updated.RemoteReply != "Rendered frame.png" {
		t.Fatalf("relay done: code=%d %+v", code, updated)
	}
}
