package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func newRelayEnv(t *testing.T, fb *settings.Fallback) (*Registry, *store.Store, *mux.Fake, *clock, store.Project) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	root := t.TempDir()
	proj := store.Project{ID: "app", Name: "app", Root: root, Source: store.SourceAPI, CreatedAt: 100}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	f := mux.NewFake()
	c := &clock{t: time.Unix(1797200000, 0)}
	r := New(Deps{
		Store: st, Mux: f, Device: "pc", APIURL: "http://127.0.0.1:0",
		Commands: map[string]string{"claude": "claude", "agy": "agy", "codex": "codex"},
		Now:      func() time.Time { return c.t },
		Budget:   func() store.Budget { return store.Budget{WarnPct: 15, StopPct: 30} },
		Fallback: func() settings.Fallback { return *fb },
	})
	return r, st, f, c, proj
}

func TestAutoRelayOnQuotaAndPoolSkip(t *testing.T) {
	ctx := context.Background()
	fb := settings.Fallback{
		Mode:    settings.FallbackModeBoth,
		OnQuota: true,
		OnError: true,
		MaxHops: 2,
		Rules: []settings.FallbackRule{
			{
				FromKind:  "claude",
				FromModel: "opus",
				Chain: []settings.FallbackTarget{
					{Kind: "agy", Model: "gemini-4-carbon"},
					{Kind: "codex"},
				},
			},
		},
	}
	r, st, _, c, proj := newRelayEnv(t, &fb)

	// Start a Claude Opus agent in Co-Pilot mode.
	v, err := r.Create(ctx, CreateOpts{
		Project: proj.ID,
		Agent:   "claude",
		Model:   "claude-opus-4-6",
		Task:    "Implement WebGL shader",
	})
	if err != nil {
		t.Fatal(err)
	}
	orig := v.Agents[0]

	// Record free agy-gemini quota (20%) and push orig past its 30% StopPct budget.
	if err := st.AddQuota(ctx, agent.Quota{Pool: "agy-gemini", Window: agent.Window5h, Used: 20, Resets: c.t.Add(3 * time.Hour).Unix()}, c.t.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := st.PutUsage(ctx, store.Usage{AgentID: orig.ID, Share5h: 35}); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	if err := r.checkBudget(ctx, orig.ID); err != nil {
		r.mu.Unlock()
		t.Fatal(err)
	}
	r.mu.Unlock()

	got, err := r.Get(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Agents) != 2 {
		t.Fatalf("expected replacement agent spawned, got %d agents: %+v", len(got.Agents), got.Agents)
	}
	rep := got.Agents[1]
	if rep.Kind != "agy" || rep.Model != "gemini-4-carbon" || rep.Cwd != orig.Cwd {
		t.Fatalf("unexpected replacement agent: %+v", rep)
	}
	if !strings.Contains(rep.Task, "Tofu Relay Handoff") || !strings.Contains(rep.Task, "Implement WebGL shader") {
		t.Fatalf("replacement brief missing handoff context: %q", rep.Task)
	}

	// Mailbox should contain a concise Relay broadcast.
	msgs, err := st.ListTeamMessages(ctx, v.ID, "", false, 20)
	if err != nil || len(msgs) == 0 || !strings.Contains(msgs[len(msgs)-1].Body, "Relay") {
		t.Fatalf("expected relay mailbox message, got %+v %v", msgs, err)
	}

	// Now exhaust agy-gemini (98%) and start a second Opus session -> must skip Carbon and pick Codex!
	if err := st.AddQuota(ctx, agent.Quota{Pool: "agy-gemini", Window: agent.Window5h, Used: 98, Resets: c.t.Add(3 * time.Hour).Unix()}, c.t.Unix()); err != nil {
		t.Fatal(err)
	}
	v2, err := r.Create(ctx, CreateOpts{Project: proj.ID, Agent: "claude", Model: "claude-opus-4-6", Task: "Build parser"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutUsage(ctx, store.Usage{AgentID: v2.Agents[0].ID, Share5h: 40}); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	_ = r.checkBudget(ctx, v2.Agents[0].ID)
	r.mu.Unlock()

	got2, _ := r.Get(ctx, v2.ID)
	if len(got2.Agents) != 2 || got2.Agents[1].Kind != "codex" {
		t.Fatalf("expected pool-aware skip to codex, got %+v", got2.Agents)
	}
}

func TestAutoRelayAdoptsOrchestraHandoffAndRespectsMaxHops(t *testing.T) {
	ctx := context.Background()
	fb := settings.Fallback{
		Mode:    settings.FallbackModeFactory,
		OnQuota: true,
		OnError: true,
		MaxHops: 1,
		Rules: []settings.FallbackRule{
			{
				FromKind: "claude",
				Chain:    []settings.FallbackTarget{{Kind: "agy", Model: "gemini-4-carbon"}},
			},
			{
				FromKind: "agy",
				Chain:    []settings.FallbackTarget{{Kind: "codex"}},
			},
		},
	}
	r, st, f, c, proj := newRelayEnv(t, &fb)

	team := &store.Team{
		ClaudeAuto: true,
		Members: []store.Member{
			{Role: store.Orchestrator, Kind: "agy"},
			{Role: "architect", Kind: "claude", Model: "claude-opus-4-6", Max: 1},
		},
	}
	v, err := r.Create(ctx, CreateOpts{
		Project: proj.ID,
		Team:    team,
		Factory: &store.FactoryConfig{Enabled: true, ClaudeCapPct: 65, AgyCapPct: 80},
	})
	if err != nil {
		t.Fatal(err)
	}
	orch := v.Agents[0]
	key := keyOf(t, f, orch)

	// Orchestrator asks architect (Claude Opus).
	h, err := r.Ask(ctx, orch.ID, key, "architect", "Design the save format")
	if err != nil {
		t.Fatal(err)
	}
	archID := h.To

	// Architect enters working then hits fatal error -> auto-relay in Factory mode should
	// spawn Agy Carbon, preserve role "architect", and adopt the open handoff!
	observe(t, r, c, archID, agent.Registered, agent.Prompted)
	observe(t, r, c, archID, agent.Failed)

	got, _ := r.Get(ctx, v.ID)
	if len(got.Agents) != 3 {
		t.Fatalf("expected 3 agents (orch + failed claude + replacement agy), got %d", len(got.Agents))
	}
	rep := got.Agents[2]
	if rep.Kind != "agy" || rep.Model != "gemini-4-carbon" || rep.Role != "architect" {
		t.Fatalf("unexpected replacement worker: %+v", rep)
	}
	if len(got.Handoffs) != 1 || got.Handoffs[0].To != rep.ID || got.Handoffs[0].State != HandStarting {
		t.Fatalf("expected open handoff adopted by replacement %s, got %+v", rep.ID, got.Handoffs)
	}

	// If replacement ALSO fails, MaxHops=1 must prevent chaining a second time to codex.
	observe(t, r, c, rep.ID, agent.Registered, agent.Prompted)
	observe(t, r, c, rep.ID, agent.Failed)
	gotAfter, _ := r.Get(ctx, v.ID)
	if len(gotAfter.Agents) != 3 {
		t.Fatalf("MaxHops=1 must stop second automatic hop, got %d agents", len(gotAfter.Agents))
	}

	// Manual 1-click RelayAgent still works even after MaxHops or when Mode=="off".
	fb.Mode = settings.FallbackModeOff
	res, err := r.RelayAgent(ctx, v.ID, rep.ID, RelayOpts{})
	if err != nil {
		t.Fatalf("manual RelayAgent failed: %v", err)
	}
	if res.Agent.Kind != "codex" || res.Agent.Role != "architect" || res.Replaced != rep.ID {
		t.Fatalf("unexpected manual relay result: %+v", res)
	}
	_ = st
}

func TestAutoRelayOnUnexpectedCrashSkipsIdleExit(t *testing.T) {
	ctx := context.Background()
	fb := settings.Fallback{
		Mode:    settings.FallbackModeBoth,
		OnQuota: true,
		OnError: true,
		MaxHops: 2,
		Rules: []settings.FallbackRule{
			{FromKind: "claude", Chain: []settings.FallbackTarget{{Kind: "agy", Model: "gemini-4-carbon"}}},
		},
	}
	r, _, f, c, proj := newRelayEnv(t, &fb)

	// Case 1: Idle agent exits cleanly -> must NOT auto-relay.
	vIdle, err := r.Create(ctx, CreateOpts{Project: proj.ID, Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	observe(t, r, c, vIdle.Agents[0].ID, agent.Registered)
	_ = f.KillSession(ctx, vIdle.Agents[0].MuxSession)
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	gotIdle, _ := r.Get(ctx, vIdle.ID)
	if len(gotIdle.Agents) != 1 {
		t.Fatalf("clean idle exit must NOT auto-relay, got %d agents", len(gotIdle.Agents))
	}

	// Case 2: Working agent crashes (pane vanishes) -> MUST auto-relay!
	vWork, err := r.Create(ctx, CreateOpts{Project: proj.ID, Agent: "claude", Task: "Run migration"})
	if err != nil {
		t.Fatal(err)
	}
	observe(t, r, c, vWork.Agents[0].ID, agent.Registered, agent.Prompted)
	_ = f.KillSession(ctx, vWork.Agents[0].MuxSession)
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	gotWork, _ := r.Get(ctx, vWork.ID)
	if len(gotWork.Agents) != 2 || gotWork.Agents[1].Kind != "agy" || gotWork.Agents[1].Model != "gemini-4-carbon" {
		t.Fatalf("unexpected crash while working should auto-relay, got %+v", gotWork.Agents)
	}
}
