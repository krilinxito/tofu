package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestUpdateTeamLive(t *testing.T) {
	r, f, _, _ := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: chart()})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)
	h, err := r.Ask(ctx, o.ID, key, "frontend", "Build navbar")
	if err != nil {
		t.Fatal(err)
	}

	// Add a new role (qa) and rename frontend -> ui while running.
	next := chart()
	for i := range next.Members {
		if next.Members[i].Role == "frontend" {
			next.Members[i].Role = "ui"
		}
	}
	next.Members = append(next.Members, store.Member{Role: "qa", Kind: "agy", ReportsTo: "orchestrator"})
	v2, err := r.UpdateTeam(ctx, v.ID, *next, map[string]string{"frontend": "ui"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v2.Team.Members) != 5 {
		t.Fatalf("members = %d", len(v2.Team.Members))
	}
	if a := agentOf(t, r, v.ID, h.To); a.Role != "ui" {
		t.Fatalf("renamed live agent role = %q, want ui", a.Role)
	}
	// The orchestrator can immediately ask the newly added role.
	if _, err := r.Ask(ctx, o.ID, key, "qa", "Run checks"); err != nil {
		t.Fatalf("ask new role: %v", err)
	}
	// Solo sessions cannot be updated as a team.
	solo, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	if _, err := r.UpdateTeam(ctx, solo.ID, *next, nil); !errors.Is(err, errs.Conflict) {
		t.Fatalf("solo update: %v", err)
	}
	// Ended orchestra sessions can still have their architecture edited before resuming.
	tr := filepath.Join(t.TempDir(), "conv.jsonl")
	os.WriteFile(tr, []byte(`{"type":"user","message":{"content":"hi"}}`+"\n"), 0o644)
	if err := r.Observe(ctx, o.ID, o.Kind, r.d.Now(), agent.Batch{Conversation: "conv-12345678", Transcript: tr, Events: []agent.Event{{Type: agent.Prompted}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.End(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	next.Members = append(next.Members, store.Member{Role: "docs", Kind: "agy", ReportsTo: "orchestrator"})
	v3, err := r.UpdateTeam(ctx, v.ID, *next, nil)
	if err != nil {
		t.Fatalf("update ended team: %v", err)
	}
	if len(v3.Team.Members) != 6 {
		t.Fatalf("ended team members = %d, want 6", len(v3.Team.Members))
	}
}

func TestOpenCodeAndCodexSupport(t *testing.T) {
	if err := CheckTeam(&store.Team{Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "coder", Kind: "opencode"},
		{Role: "reviewer", Kind: "codex", Model: "gpt-5-codex"},
	}}); err != nil {
		t.Fatalf("CheckTeam with opencode & codex: %v", err)
	}
	if err := checkSpec("opencode", "anthropic/claude-sonnet-4", "", ""); err != nil {
		t.Fatalf("opencode should allow --model: %v", err)
	}
	if err := checkSpec("opencode", "", "high", "bypass"); err != nil {
		t.Fatalf("opencode takes an effort and bypass: %v", err)
	}
	if err := checkSpec("opencode", "", "", "auto"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("opencode has no auto mode: %v", err)
	}
	if err := checkSpec("codex", "gpt-5-codex", "", ""); err != nil {
		t.Fatalf("codex should allow --model: %v", err)
	}
	if err := checkSpec("codex", "gpt-5-codex", "high", "plan"); err != nil {
		t.Fatalf("codex takes an effort and plan: %v", err)
	}
	if err := checkSpec("codex", "", "none", ""); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("codex has no effort none: %v", err)
	}
	if got := flags("codex", "gpt-5-codex", "low", "plan"); got != " -c model_reasoning_effort='low' --model 'gpt-5-codex' -s read-only" {
		t.Fatalf("codex in a terminal: %q", got)
	}
}

func TestRemoteDeviceHandoffRelay(t *testing.T) {
	r, f, _, c := setup(t)
	r.d.Tags = []string{"desktop", "local-tag"}

	// Validate Device names in CheckTeam.
	for _, badDev := range []string{"-bad", "bad space", "bad/slash", strings.Repeat("a", 41)} {
		tm := &store.Team{Members: []store.Member{
			{Role: "orchestrator", Kind: "claude"},
			{Role: "render", Kind: "agy", Device: badDev},
		}}
		if err := CheckTeam(tm); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("device %q: expected BadRequest, got %v", badDev, err)
		}
	}

	// Orchestrator runs locally; render runs remotely on "pc-gpu" (even using a
	// kind not installed locally); remote-claude also targets "pc-gpu"; local-tagged
	// matches this daemon's tag and stays local.
	tm := &store.Team{
		ClaudeAuto: false,
		Members: []store.Member{
			{Role: "orchestrator", Kind: "claude"},
			{Role: "render", Kind: "codex", Device: " PC-GPU ", Max: 1},
			{Role: "remote-claude", Kind: "claude", Device: "pc-gpu"},
			{Role: "helper", Kind: "agy", Device: "LOCAL-TAG"},
		},
	}
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: tm})
	if err != nil {
		t.Fatalf("create team with remote roles: %v", err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)

	// Device is normalized and preserved in Team() view.
	tv, err := r.Team(ctx, o.ID, key)
	if err != nil {
		t.Fatal(err)
	}
	rm, ok := tv.Team.Member("render")
	if !ok || rm.Device != "pc-gpu" {
		t.Fatalf("Team() did not preserve normalized device: %+v", rm)
	}

	// Local tag resolves as local: Ask starts a local agent instead of HandRemote.
	hl, err := r.Ask(ctx, o.ID, key, "helper", "Do local work")
	if err != nil || hl.State != HandStarting || hl.Device != "" || hl.To == "" {
		t.Fatalf("local-tagged ask: %+v %v", hl, err)
	}
	if _, err := r.RelayHandoff(ctx, v.ID, hl.ID, RelayUpdate{State: HandWorking}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("relay local handoff should fail with Conflict, got %v", err)
	}

	// Remote agy/codex role moves directly to HandRemote without starting a local agent.
	h, err := r.Ask(ctx, o.ID, key, "render", "Render scene 42")
	if err != nil {
		t.Fatalf("ask render: %v", err)
	}
	if h.State != HandRemote || h.Device != "pc-gpu" || h.To != "" {
		t.Fatalf("remote handoff = %+v, want state=remote device=pc-gpu to=''", h)
	}
	// Max=1 prevents a second concurrent remote handoff for the same role.
	if _, err := r.Ask(ctx, o.ID, key, "render", "Render scene 43"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("expected Conflict at remote max, got %v", err)
	}
	// Invalid relay state is rejected.
	if _, err := r.RelayHandoff(ctx, v.ID, h.ID, RelayUpdate{State: "bogus"}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("invalid relay state: %v", err)
	}

	// Relay HandRemote -> HandWorking -> HandDone with a reply.
	h1, err := r.RelayHandoff(ctx, v.ID, h.ID, RelayUpdate{
		State:         HandWorking,
		RemoteSession: "rem-sess-1",
		RemoteAgent:   "rem-agent-1",
	})
	if err != nil || h1.State != HandWorking || h1.RemoteSession != "rem-sess-1" || h1.RemoteAgent != "rem-agent-1" {
		t.Fatalf("relay working: %+v %v", h1, err)
	}
	c.t = c.t.Add(30 * time.Second)
	wantReply := "Rendered scene 42 to out/scene42.png"
	h2, err := r.RelayHandoff(ctx, v.ID, h.ID, RelayUpdate{
		State: HandDone,
		Reply: wantReply,
	})
	if err != nil || h2.State != HandDone || h2.DoneAt == 0 || h2.RemoteReply != wantReply ||
		h2.RemoteSession != "rem-sess-1" || h2.RemoteAgent != "rem-agent-1" {
		t.Fatalf("relay done: %+v %v", h2, err)
	}
	// Wait returns the exact remote reply.
	got, reply, err := r.Wait(ctx, o.ID, key, h.ID, time.Second)
	if err != nil || got.State != HandDone || reply != wantReply {
		t.Fatalf("Wait remote: %+v %q %v", got, reply, err)
	}
	// Closed remote handoff refuses further relays.
	if _, err := r.RelayHandoff(ctx, v.ID, h.ID, RelayUpdate{State: HandDone}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("relay closed handoff: %v", err)
	}

	// Remote Claude role still requires HandApproval before moving to HandRemote.
	hc, err := r.Ask(ctx, o.ID, key, "remote-claude", "Review the shader")
	if err != nil {
		t.Fatalf("ask remote-claude: %v", err)
	}
	if hc.State != HandApproval || hc.Device != "pc-gpu" || hc.To != "" {
		t.Fatalf("remote claude before approval: %+v", hc)
	}
	if _, err := r.RelayHandoff(ctx, v.ID, hc.ID, RelayUpdate{State: HandWorking}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("relay before approval should fail with Conflict, got %v", err)
	}
	approved, err := r.Approve(ctx, v.ID, hc.ID, true, "")
	if err != nil || approved.State != HandRemote || approved.Device != "pc-gpu" || approved.To != "" {
		t.Fatalf("approve remote claude: %+v %v", approved, err)
	}
	if _, err := r.RelayHandoff(ctx, v.ID, hc.ID, RelayUpdate{State: HandDone, Reply: "Shader looks clean."}); err != nil {
		t.Fatalf("relay approved remote claude: %v", err)
	}
	gotC, replyC, err := r.Wait(ctx, o.ID, key, hc.ID, time.Second)
	if err != nil || gotC.State != HandDone || replyC != "Shader looks clean." {
		t.Fatalf("Wait approved remote claude: %+v %q %v", gotC, replyC, err)
	}

	// UpdateTeam preserves Device on members.
	v2, err := r.UpdateTeam(ctx, v.ID, *v.Team, nil)
	if err != nil {
		t.Fatalf("UpdateTeam: %v", err)
	}
	if m, ok := v2.Team.Member("render"); !ok || m.Device != "pc-gpu" {
		t.Fatalf("UpdateTeam lost device: %+v", m)
	}
}
