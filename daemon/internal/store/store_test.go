package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

var ctx = context.Background()

func open(t *testing.T) (*Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "nested", "tofu.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, p
}

func TestMigrateIsIdempotent(t *testing.T) {
	s, p := open(t)
	s.Close()
	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	var v int
	s2.db.QueryRow("PRAGMA user_version").Scan(&v)
	if v != len(migrations) {
		t.Fatalf("user_version %d", v)
	}
}

func TestProjects(t *testing.T) {
	s, _ := open(t)
	s.UpsertProject(ctx, Project{ID: "b", Root: `C:\b`, Source: SourceAPI, CreatedAt: 1})
	s.UpsertProject(ctx, Project{ID: "a", Root: `C:\a`, Source: SourceAPI, CreatedAt: 1})
	s.UpsertProject(ctx, Project{ID: "a", Root: `C:\a2`, Source: SourceConfig, VCS: "git", Remote: "https://github.com/x/a", CreatedAt: 9})
	ps, err := s.ListProjects(ctx)
	if err != nil || len(ps) != 2 {
		t.Fatalf("%+v %v", ps, err)
	}
	a := ps[0]
	if a.ID != "a" || a.Root != `C:\a2` || a.Source != SourceConfig || a.VCS != "git" || a.Remote == "" || a.CreatedAt != 1 {
		t.Fatalf("upsert: %+v", a)
	}
	if _, err := s.GetProject(ctx, "zz"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "zz"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func seed(t *testing.T, s *Store) {
	t.Helper()
	s.UpsertProject(ctx, Project{ID: "p", Root: `C:\p`, Source: SourceAPI})
	s.UpsertProject(ctx, Project{ID: "q", Root: `C:\q`, Source: SourceAPI})
	for i, x := range []Session{{ID: "S1", ProjectID: "p"}, {ID: "S2", ProjectID: "p"}, {ID: "S3", ProjectID: "q"}} {
		x.CreatedAt = int64(i)
		if err := s.InsertSession(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	for i, a := range []Agent{
		{ID: "A1", SessionID: "S1", Kind: "claude", MuxSession: "tofu-p-a1"},
		{ID: "A2", SessionID: "S1", Kind: "agy", MuxSession: "tofu-p-a2"},
		{ID: "A3", SessionID: "S2", Kind: "shell", MuxSession: "tofu-p-a3"},
	} {
		a.State, a.CreatedAt = "starting", int64(i)
		if err := s.InsertAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionsAndAgents(t *testing.T) {
	s, _ := open(t)
	seed(t, s)

	x, _ := s.GetSession(ctx, "S2")
	x.Title, x.EndedAt = "done", 42
	if err := s.UpdateSession(ctx, x); err != nil {
		t.Fatal(err)
	}
	live, _ := s.ListSessions(ctx, "", false)
	if len(live) != 2 || live[0].ID != "S3" {
		t.Fatalf("live: %+v", live)
	}
	all, _ := s.ListSessions(ctx, "p", true)
	if len(all) != 2 || all[0].ID != "S2" || all[0].Title != "done" || all[0].EndedAt != 42 {
		t.Fatalf("all p: %+v", all)
	}

	as, _ := s.ListAgents(ctx, "S1")
	if len(as) != 2 || as[0].ID != "A1" || as[1].Kind != "agy" {
		t.Fatalf("agents: %+v", as)
	}
	a := as[0]
	a.State, a.MuxPane, a.EndedAt = "ended", "%9", 7
	if err := s.UpdateAgent(ctx, a); err != nil {
		t.Fatal(err)
	}
	liveAgents, _ := s.ListLiveAgents(ctx)
	if len(liveAgents) != 2 {
		t.Fatalf("live agents: %+v", liveAgents)
	}
	if got, err := s.FindAgentByMux(ctx, "tofu-p-a1"); err != nil || got.ID != "A1" || got.EndedAt != 7 {
		t.Fatalf("by mux: %+v %v", got, err)
	}
	if n, _ := s.CountLiveSessions(ctx, "p"); n != 1 {
		t.Fatalf("live sessions in p: %d", n)
	}
	for _, err := range []error{
		s.UpdateSession(ctx, Session{ID: "nope"}),
		s.UpdateAgent(ctx, Agent{ID: "nope"}),
		s.DeleteSession(ctx, "nope"),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	}
}

func TestAgentNeedsSession(t *testing.T) {
	s, _ := open(t)
	if err := s.InsertAgent(ctx, Agent{ID: "X", SessionID: "missing", Kind: "claude", State: "starting"}); err == nil {
		t.Fatal("foreign key not enforced")
	}
}

func TestDeleteCascades(t *testing.T) {
	s, _ := open(t)
	seed(t, s)
	s.db.Exec(`INSERT INTO subagents (agent_id, id, type) VALUES ('A1', 'sub1', 'Explore')`)
	s.db.Exec(`INSERT INTO events (agent_id, ts, kind) VALUES ('A1', 1, 'x')`)
	if err := s.DeleteSession(ctx, "S1"); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM agents WHERE session_id='S1') + (SELECT COUNT(*) FROM subagents) + (SELECT COUNT(*) FROM events)`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows left after delete", n)
	}
	// Deleting a project removes its whole history.
	if err := s.DeleteProject(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, "S2"); !errors.Is(err, ErrNotFound) {
		t.Fatal("session survived project delete")
	}
	if _, err := s.GetAgent(ctx, "A3"); !errors.Is(err, ErrNotFound) {
		t.Fatal("agent survived project delete")
	}
}

func TestPrune(t *testing.T) {
	s, _ := open(t)
	seed(t, s)
	for id, ended := range map[string]int64{"S1": 100, "S2": 500} {
		x, _ := s.GetSession(ctx, id)
		x.EndedAt = ended
		s.UpdateSession(ctx, x)
	}
	n, err := s.PruneSessions(ctx, 200)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if _, err := s.GetSession(ctx, "S1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("S1 should be pruned")
	}
	for _, id := range []string{"S2", "S3"} {
		if _, err := s.GetSession(ctx, id); err != nil {
			t.Fatalf("%s should stay: %v", id, err)
		}
	}
}

func TestSessionTriageAndReviewLoopCapRoundTrip(t *testing.T) {
	s, _ := open(t)
	s.UpsertProject(ctx, Project{ID: "p", Root: `C:\p`, Source: SourceAPI})
	capVal := 5
	zeroVal := 0
	x := Session{
		ID:           "S-TRIAGE",
		ProjectID:    "p",
		Title:        "Inbox flow",
		CreatedAt:    100,
		UpdatedAt:    100,
		Pinned:       true,
		SnoozedUntil: 999999,
		Settled:      false,
		Team: &Team{
			MaxReviewLoops: &capVal,
			Members:        []Member{{Role: Orchestrator, Kind: "claude"}, {Role: "reviewer", Kind: "agy"}},
		},
	}
	if err := s.InsertSession(ctx, x); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSession(ctx, x.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Pinned || got.SnoozedUntil != 999999 || got.Settled {
		t.Fatalf("unexpected triage fields: %+v", got)
	}
	if got.Team == nil || got.Team.EffectiveMaxReviewLoops() != 5 {
		t.Fatalf("unexpected max_review_loops: %+v", got.Team)
	}
	// Update to settled + unlimited review loops (0 must survive JSON round-trip).
	got.Pinned = false
	got.SnoozedUntil = 0
	got.Settled = true
	got.Team.MaxReviewLoops = &zeroVal
	if err := s.UpdateSession(ctx, got); err != nil {
		t.Fatal(err)
	}
	got2, err := s.GetSession(ctx, x.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Pinned || got2.SnoozedUntil != 0 || !got2.Settled {
		t.Fatalf("updated triage mismatch: %+v", got2)
	}
	if got2.Team == nil || got2.Team.MaxReviewLoops == nil || got2.Team.EffectiveMaxReviewLoops() != 0 {
		t.Fatalf("explicit 0 max_review_loops must survive round-trip: %+v", got2.Team)
	}
	// Unset team defaults to 3.
	if (&Team{}).EffectiveMaxReviewLoops() != DefaultMaxReviewLoops {
		t.Fatalf("unset default should be %d", DefaultMaxReviewLoops)
	}
}
