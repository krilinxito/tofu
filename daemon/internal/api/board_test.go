package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

func (e *env) withHeader(t *testing.T, method, path, key, value string, body any, out any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1"+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set(key, value)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func TestBoard(t *testing.T) {
	e := newEnv(t)
	var list struct{ Cards []board.Card }
	if c := e.do(t, "GET", "/projects/scratch/cards", nil, &list); c != 200 || len(list.Cards) != 0 {
		t.Fatalf("empty board: %d %+v", c, list)
	}
	var card board.Card
	if c := e.do(t, "POST", "/projects/scratch/cards", map[string]string{"title": "Add search", "body": "Edge cases first", "milestone": "v1"}, &card); c != 201 ||
		card.ID == "" || card.Status != board.Todo || card.Created == "" {
		t.Fatalf("create: %d %+v", c, card)
	}
	if c := e.do(t, "POST", "/projects/scratch/cards", map[string]string{"title": ""}, nil); c != 400 {
		t.Fatalf("no title: %d", c)
	}
	if c := e.do(t, "GET", "/projects/scratch/cards/..%2Fx", nil, nil); c != 400 {
		t.Fatalf("bad id: %d", c)
	}
	path := "/projects/scratch/cards/" + card.ID
	var moved board.Card
	if c := e.withHeader(t, "PUT", path, "If-Match", card.ETag, map[string]string{"status": "review"}, &moved); c != 200 || moved.Status != board.Review || moved.Body != "Edge cases first" {
		t.Fatalf("move: %d %+v", c, moved)
	}
	if c := e.withHeader(t, "PUT", path, "If-Match", card.ETag, map[string]string{"status": "done"}, nil); c != 409 {
		t.Fatalf("stale etag: %d", c)
	}

	// Starting it: a session with the card as the agent's task, and the card
	// moves to doing with the session linked.
	if c := e.do(t, "POST", path+"/start", map[string]any{"kind": "claude", "worktree": true}, nil); c != 400 {
		t.Fatalf("worktree outside git: %d", c)
	}
	if c := e.do(t, "POST", path+"/start", map[string]any{"kind": "shell"}, nil); c != 400 {
		t.Fatalf("shell: %d", c)
	}
	var started struct {
		Session session.View
		Card    board.Card
	}
	if c := e.do(t, "POST", path+"/start", map[string]any{"kind": "claude", "stop_pct": 12}, &started); c != 201 {
		t.Fatalf("start: %d", c)
	}
	s := started.Session
	if s.Title != "Add search" || len(s.Agents) != 1 || s.Agents[0].Task != "Add search\n\nEdge cases first" || s.Agents[0].Budget.StopPct != 12 {
		t.Fatalf("session: %+v", s)
	}
	if started.Card.Status != board.Doing || started.Card.Session != s.ID || started.Card.Device != "pc" {
		t.Fatalf("card: %+v", started.Card)
	}
	var sessions struct{ Sessions []session.View }
	if e.do(t, "GET", "/sessions", nil, &sessions); len(sessions.Sessions) != 1 {
		t.Fatalf("failed starts left sessions: %d", len(sessions.Sessions))
	}

	// Roadmap.
	var rm board.Roadmap
	if c := e.withHeader(t, "PUT", "/projects/scratch/roadmap", "If-Match", "", map[string]string{"text": "## v1\n- [x] board\n"}, &rm); c != 200 || len(rm.Milestones) != 1 {
		t.Fatalf("roadmap: %d %+v", c, rm)
	}
	if c := e.withHeader(t, "PUT", "/projects/scratch/roadmap", "If-Match", "", map[string]string{"text": "x"}, nil); c != 409 {
		t.Fatalf("roadmap overwrite: %d", c)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "scratch", ".tofu", "roadmap.md")); err != nil {
		t.Fatal(err)
	}
	if c := e.withHeader(t, "DELETE", path, "If-Match", started.Card.ETag, nil, nil); c != 204 {
		t.Fatalf("delete: %d", c)
	}
}
