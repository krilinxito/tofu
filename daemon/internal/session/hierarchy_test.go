package session

import (
	"errors"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// chart: orchestrator → backend → db; orchestrator → frontend.
func chart() *store.Team {
	return &store.Team{Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "backend", Kind: "agy", Brief: "You lead the backend. Hand db its tasks.", Subagents: true},
		{Role: "db", Kind: "agy", ReportsTo: "backend", Brief: "You own the schema."},
		{Role: "frontend", Kind: "agy", ReportsTo: "orchestrator"},
	}}
}

func TestCheckTeamHierarchy(t *testing.T) {
	tm := chart()
	if err := CheckTeam(tm); err != nil {
		t.Fatal(err)
	}
	if m, _ := tm.Member("frontend"); m.ReportsTo != "" || m.Lead() != "orchestrator" {
		t.Fatalf("explicit orchestrator kept implicit: %+v", m)
	}
	if got := len(tm.Reports("backend")); got != 1 {
		t.Fatalf("backend reports: %d", got)
	}
	bad := map[string]func(*store.Team){
		"unknown lead": func(t *store.Team) { t.Members[2].ReportsTo = "nobody" },
		"itself":       func(t *store.Team) { t.Members[2].ReportsTo = "db" },
		"loop":         func(t *store.Team) { t.Members[1].ReportsTo = "db" },
		"orchestrator reports": func(t *store.Team) {
			t.Members[0].ReportsTo = "backend"
		},
		"long context": func(t *store.Team) { t.Members[1].Context = strings.Repeat("x", maxContext+1) },
		"unknown kind": func(t *store.Team) { t.Members[1].Kind = "gpt" },
	}
	for name, change := range bad {
		tm := chart()
		change(tm)
		if err := CheckTeam(tm); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Too deep: a chain of five leads under the orchestrator.
	deep := &store.Team{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}}}
	prev := ""
	for _, r := range []string{"a", "b", "c", "d", "e"} {
		deep.Members = append(deep.Members, store.Member{Role: r, Kind: "agy", ReportsTo: prev})
		prev = r
	}
	if err := CheckTeam(deep); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("five levels: %v", err)
	}
	deep.Members = deep.Members[:5]
	if err := CheckTeam(deep); err != nil {
		t.Fatalf("four levels: %v", err)
	}
}

func TestTeamLeadsDelegate(t *testing.T) {
	r, f, _, c := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: chart()})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)

	// The orchestrator hands out only to its own reports.
	if _, err := r.Ask(ctx, o.ID, key, "db", "x"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("orchestrator to db: %v", err)
	}
	h, err := r.Ask(ctx, o.ID, key, "backend", "Add a users table and its API")
	if err != nil || h.By != "orchestrator" {
		t.Fatalf("%+v %v", h, err)
	}
	lead := agentOf(t, r, v.ID, h.To)
	// A new agent gets its role's brief, then the task, in one message.
	observe(t, r, c, lead.ID, agent.Registered)
	typed(t, f, lead, "text:You lead the backend. Hand db its tasks.\nkey:C-j\nkey:C-j\ntext:Add a users table and its API")
	observe(t, r, c, lead.ID, agent.Prompted)

	lkey := keyOf(t, f, lead)
	if _, err := r.Ask(ctx, lead.ID, lkey, "frontend", "x"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("lead to a sibling: %v", err)
	}
	hd, err := r.Ask(ctx, lead.ID, lkey, "db", "Write the migration")
	if err != nil || hd.By != "backend" || hd.Role != "db" {
		t.Fatalf("%+v %v", hd, err)
	}
	db := agentOf(t, r, v.ID, hd.To)
	if db.Task != "Write the migration" {
		t.Fatalf("the agent keeps its task, not the brief: %q", db.Task)
	}
	observe(t, r, c, db.ID, agent.Registered)
	typed(t, f, db, "text:You own the schema.\nkey:C-j\nkey:C-j\ntext:Write the migration")
	// db leads nobody; nor may it stop its lead.
	if _, err := r.Ask(ctx, db.ID, keyOf(t, f, db), "backend", "x"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("worker asks: %v", err)
	}
	if err := r.StopMember(ctx, db.ID, keyOf(t, f, db), lead.ID); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("worker stops its lead: %v", err)
	}
	// The team list hides briefs and positions.
	tv, err := r.Team(ctx, lead.ID, lkey)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range tv.Team.Members {
		if m.Brief != "" || m.Context != "" {
			t.Fatalf("brief in the list: %+v", m)
		}
	}
	// The lead may stop its own report.
	if err := r.StopMember(ctx, lead.ID, lkey, db.ID); err != nil {
		t.Fatal(err)
	}
}

func TestBlueprints(t *testing.T) {
	r, _, _, _ := setup(t)
	if _, err := r.SaveBlueprint(ctx, "", store.Blueprint{Name: " ", Team: *chart()}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("no name: %v", err)
	}
	tm := chart()
	tm.ClaudeAuto, tm.PlanFirst = true, true
	b, err := r.SaveBlueprint(ctx, "", store.Blueprint{Name: "Backend pair", Team: *tm})
	if err != nil {
		t.Fatal(err)
	}
	if b.ID == "" || b.Source != "device" || b.Team.ClaudeAuto || !b.Team.PlanFirst {
		t.Fatalf("%+v", b)
	}
	for _, m := range b.Team.Members {
		if m.Brief != "" {
			t.Fatalf("a blueprint keeps no brief: %+v", m)
		}
	}
	b.Name = "Backend trio"
	if _, err := r.SaveBlueprint(ctx, b.ID, b); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveBlueprint(ctx, "missing", b); !errors.Is(err, errs.NotFound) {
		t.Fatalf("replace missing: %v", err)
	}
	list, err := r.Blueprints(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Backend trio" || len(list[0].Team.Members) != 4 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := r.DeleteBlueprint(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteBlueprint(ctx, b.ID); !errors.Is(err, errs.NotFound) {
		t.Fatalf("twice: %v", err)
	}
}
