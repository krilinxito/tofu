package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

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
	ctx := context.Background()
	s.UpsertProject(ctx, Project{ID: "b", Name: "b", Root: `C:\b`, CreatedAt: 1})
	s.UpsertProject(ctx, Project{ID: "a", Name: "a", Root: `C:\a`, CreatedAt: 1})
	s.UpsertProject(ctx, Project{ID: "a", Name: "a", Root: `C:\a2`, CreatedAt: 9})
	ps, err := s.ListProjects(ctx)
	if err != nil || len(ps) != 2 || ps[0].ID != "a" || ps[0].Root != `C:\a2` || ps[0].CreatedAt != 1 {
		t.Fatalf("%+v %v", ps, err)
	}
}

func TestSessions(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	s.UpsertProject(ctx, Project{ID: "p", Root: `C:\p`})
	s.UpsertProject(ctx, Project{ID: "q", Root: `C:\q`})
	for i, id := range []string{"01A", "01B", "01C"} {
		proj := "p"
		if id == "01C" {
			proj = "q"
		}
		if err := s.InsertSession(ctx, Session{ID: id, ProjectID: proj, Agent: "claude", State: "starting", CreatedAt: int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	x, err := s.GetSession(ctx, "01B")
	if err != nil || x.Agent != "claude" || x.EndedAt != 0 {
		t.Fatalf("%+v %v", x, err)
	}
	x.State, x.EndedAt, x.MuxPane, x.Title = "ended", 42, "%3", "hi"
	if err := s.UpdateSession(ctx, x); err != nil {
		t.Fatal(err)
	}
	live, _ := s.ListSessions(ctx, "", false)
	if len(live) != 2 || live[0].ID != "01C" {
		t.Fatalf("live: %+v", live)
	}
	all, _ := s.ListSessions(ctx, "p", true)
	if len(all) != 2 || all[0].ID != "01B" || all[0].EndedAt != 42 || all[0].MuxPane != "%3" || all[0].Title != "hi" {
		t.Fatalf("all p: %+v", all)
	}
	if _, err := s.GetSession(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.UpdateSession(ctx, Session{ID: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
