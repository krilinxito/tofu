package api

import (
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestBlueprintRoutes(t *testing.T) {
	e := newEnv(t)
	team := map[string]any{"members": []map[string]any{
		{"role": "orchestrator", "kind": "claude"},
		{"role": "api", "kind": "agy", "context": "Go, stdlib only", "subagents": true, "x": 120, "y": 200},
		{"role": "db", "kind": "agy", "reports_to": "api"},
	}, "plan_first": true}
	var b store.Blueprint
	if c := e.do(t, "POST", "/blueprints", map[string]any{"name": "API pair", "team": team}, &b); c != 201 || b.ID == "" {
		t.Fatalf("create: %d %+v", c, b)
	}
	if m, _ := b.Team.Member("db"); m.ReportsTo != "api" || !b.Team.PlanFirst {
		t.Fatalf("%+v", b.Team)
	}
	if c := e.do(t, "POST", "/blueprints", map[string]any{"name": "Loop", "team": map[string]any{"members": []map[string]any{
		{"role": "orchestrator", "kind": "claude"}, {"role": "a", "kind": "agy", "reports_to": "b"}, {"role": "b", "kind": "agy", "reports_to": "a"},
	}}}, nil); c != 400 {
		t.Fatalf("loop: %d", c)
	}
	b.Name = "API trio"
	if c := e.do(t, "PUT", "/blueprints/"+b.ID, b, &b); c != 200 || b.Name != "API trio" {
		t.Fatalf("rename: %d %+v", c, b)
	}
	var list struct{ Blueprints []store.Blueprint }
	if c := e.do(t, "GET", "/blueprints", nil, &list); c != 200 || len(list.Blueprints) != 1 {
		t.Fatalf("list: %d %+v", c, list)
	}

	// Export into the project, then read it back from there.
	var x store.Blueprint
	if c := e.do(t, "POST", "/projects/scratch/blueprints", b, &x); c != 201 || x.ID != "api-trio" || x.Source != "project" {
		t.Fatalf("export: %d %+v", c, x)
	}
	if c := e.do(t, "POST", "/projects/scratch/blueprints", b, nil); c != 409 {
		t.Fatalf("export twice: %d", c)
	}
	if c := e.do(t, "POST", "/projects/scratch/blueprints", map[string]any{"name": b.Name, "team": b.Team, "replace": true}, nil); c != 201 {
		t.Fatalf("replace: %d", c)
	}
	if c := e.do(t, "GET", "/projects/scratch/blueprints", nil, &list); c != 200 || len(list.Blueprints) != 1 || list.Blueprints[0].Name != "API trio" {
		t.Fatalf("project list: %d %+v", c, list)
	}
	if c := e.do(t, "GET", "/projects/nope/blueprints", nil, nil); c != 404 {
		t.Fatalf("unknown project: %d", c)
	}

	if c := e.do(t, "DELETE", "/blueprints/"+b.ID, nil, nil); c != 204 {
		t.Fatalf("delete: %d", c)
	}
	if c := e.do(t, "DELETE", "/blueprints/"+b.ID, nil, nil); c != 404 {
		t.Fatalf("delete twice: %d", c)
	}
}
