package session

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// OpenCode agents share one MCP server per folder: theirs must be started the
// same way, and each call finds its agent by its conversation (ADR 0051).
func TestOpenCodeSharedMCP(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "P1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}
	reg := New(Deps{Store: st, Mux: mux.NewFake(), Device: "pc", APIURL: "http://127.0.0.1:47800", DataDir: dir, TofuExe: "tofu.exe"})
	var servers [2][]acp.MCPServer
	for i, conv := range []string{"ses_a", "ses_b"} {
		key := reg.agentKey("opencode")
		a := store.Agent{ID: "A" + conv, SessionID: "S1", Kind: "opencode", Conversation: conv, TeamKey: hashKey(key), State: StateIdle}
		if i == 0 {
			if err := st.InsertSession(ctx, store.Session{ID: "S1", ProjectID: "p1"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.InsertAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
		servers[i] = reg.acpMCPServers(a, "p1", key)
		ci, err := reg.VerifyCaller(ctx, reg.SharedCaller(ctx, conv), key)
		if err != nil || ci.Agent.ID != a.ID {
			t.Fatalf("%s is %q: %v", conv, ci.Agent.ID, err)
		}
	}
	if !reflect.DeepEqual(servers[0], servers[1]) {
		t.Fatalf("servers differ: %v", servers)
	}
	if id := reg.SharedCaller(ctx, "ses_other"); id != "" {
		t.Fatalf("a conversation Tofu didn't start is %q", id)
	}
	if reg.agentKey("agy") == reg.agentKey("agy") {
		t.Fatal("the other agents keep a key each")
	}
}

// OpenCode's model, effort and mode, and its limits in tokens and dollars
// (ADR 0051).
func TestOpenCodeSpecAndLimits(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "P1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}
	drv := newMockACPDriver()
	cost := 0.0
	drv.promptHook = func(_ context.Context, p acp.SessionPromptParams) (acp.SessionPromptResult, error, bool) {
		drv.mu.Lock()
		sink := drv.sinks[p.SessionID]
		cost += 0.4 // the whole conversation's, so it grows
		c := cost
		drv.mu.Unlock()
		sink.OnUpdate(acp.SessionUpdate{SessionUpdate: "usage_update", Used: 100, Size: 1000, Cost: &acp.Cost{Amount: c, Currency: "USD"}})
		return acp.SessionPromptResult{StopReason: "end_turn", Usage: &acp.TurnUsage{InputTokens: 900, OutputTokens: 100}}, nil, true
	}
	reg := New(Deps{
		Store: st, Mux: mux.NewFake(), Device: "pc", APIURL: "http://127.0.0.1:47800", DataDir: dir, TofuExe: "tofu.exe",
		Transcripts: transcript.Dirs{filepath.Join(dir, "acp-transcripts")},
		Commands:    map[string]string{"opencode": "opencode"},
		Runtime:     func() settings.RuntimeSettings { return settings.RuntimeSettings{OpenCode: settings.RuntimeACP} },
		StartACP:    func(context.Context, string) (acp.Driver, error) { return drv, nil },
	})
	defer reg.CloseACP()

	v, err := reg.Create(ctx, CreateOpts{Project: "p1", Agent: "opencode", Model: "opencode/tiny-free", Effort: "low", Mode: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	id := v.Agents[0].ID
	config := func() map[string]string {
		drv.mu.Lock()
		defer drv.mu.Unlock()
		out := map[string]string{}
		for _, c := range drv.configs {
			for k, v := range c {
				out[k] = v
			}
		}
		return out
	}
	if c := config(); c["model"] != "opencode/tiny-free" || c["effort"] != "low" || c["mode"] != "plan" {
		t.Fatalf("start config %v", c)
	}
	none := ""
	if _, err := reg.SetBudget(ctx, v.ID, id, BudgetPatch{Mode: &none}); err != nil || config()["mode"] != "build" {
		t.Fatalf("out of plan: %v %v", config(), err)
	}

	turn := func(n int) store.Agent {
		t.Helper()
		if err := reg.Input(ctx, v.ID, id, "go", true); err != nil {
			t.Fatal(err)
		}
		var a store.Agent
		eventually(t, "the turn to end", func() bool {
			a, _ = reg.d.Store.GetAgent(ctx, id)
			return a.State != StateWorking && a.CostUSD > 0.4*float64(n)-0.01
		})
		return a
	}
	if a := turn(1); a.Stopped {
		t.Fatal("stopped without a limit")
	}
	usd := 1.0
	if _, err := reg.SetBudget(ctx, v.ID, id, BudgetPatch{StopUSD: &usd}); err != nil {
		t.Fatal(err)
	}
	if a := turn(2); a.Stopped || a.CostUSD < 0.79 || a.CostUSD > 0.81 {
		t.Fatalf("below the limit: %+v", a)
	}
	if a := turn(3); !a.Stopped {
		t.Fatalf("$1.2 is past $1: %+v", a)
	}
	if err := reg.Input(ctx, v.ID, id, "more", true); err == nil {
		t.Fatal("a stopped agent takes no messages")
	}
	usd = 5
	tokens := int64(3000) // what its three turns used
	a, err := reg.SetBudget(ctx, v.ID, id, BudgetPatch{StopUSD: &usd})
	if err != nil || a.Stopped {
		t.Fatalf("raised: %+v %v", a, err)
	}
	if a, err = reg.SetBudget(ctx, v.ID, id, BudgetPatch{StopTokens: &tokens}); err != nil || !a.Stopped {
		t.Fatalf("token limit: %+v %v", a.Usage, err)
	}
	if bad := int64(-1); true {
		if _, err := reg.SetBudget(ctx, v.ID, id, BudgetPatch{StopTokens: &bad}); err == nil {
			t.Fatal("negative limit taken")
		}
	}
}

// Releasing an idle OpenCode ACP driver closes the shared process only when no
// live OpenCode sessions remain (prevents Windows worktree removal locks).
func TestOpenCodeReleaseIdleDriver(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "P1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}
	drv := newMockACPDriver()
	reg := New(Deps{
		Store: st, Mux: mux.NewFake(), Device: "pc", APIURL: "http://127.0.0.1:47800", DataDir: dir, TofuExe: "tofu.exe",
		Transcripts: transcript.Dirs{filepath.Join(dir, "acp-transcripts")},
		Commands:    map[string]string{"opencode": "opencode"},
		Runtime:     func() settings.RuntimeSettings { return settings.RuntimeSettings{OpenCode: settings.RuntimeACP} },
		StartACP:    func(context.Context, string) (acp.Driver, error) { return drv, nil },
	})
	defer reg.CloseACP()

	v, err := reg.Create(ctx, CreateOpts{Project: "p1", Agent: "opencode"})
	if err != nil {
		t.Fatal(err)
	}
	// While a session is active, releasing must keep the driver alive.
	reg.releaseIdleACPDriver("opencode")
	if !drv.Alive() {
		t.Fatal("closed opencode driver while a session was still active")
	}

	// Once the last OpenCode session is stopped, releasing closes the idle driver.
	if _, err := reg.KillAgent(ctx, v.ID, v.Agents[0].ID); err != nil {
		t.Fatal(err)
	}
	reg.releaseIdleACPDriver("opencode")
	if drv.Alive() {
		t.Fatal("expected idle opencode driver to close after last session ended")
	}
}
