package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// Codex's settings reach it as they are, and its account's windows limit its
// agents like the others' (ADR 0052).
func TestCodexSpecAndLimits(t *testing.T) {
	ctx := context.Background()
	r, drv, _, st := newACPRegistry(t)
	r.d.Transcripts = transcript.Dirs{filepath.Join(r.d.DataDir, "acp-transcripts")}
	r.d.Commands["codex"] = "codex"
	r.d.Runtime = func() settings.RuntimeSettings { return settings.RuntimeSettings{Codex: settings.RuntimeACP} }
	resets := time.Now().Add(20 * time.Hour).Unix()
	hear := func(used float64) {
		t.Helper()
		if err := r.heardQuota(ctx, []agent.Quota{{Pool: "codex", Window: agent.Window5h, Used: used, Resets: resets, Minutes: 1440}}); err != nil {
			t.Fatal(err)
		}
	}
	drv.promptHook = func(_ context.Context, p acp.SessionPromptParams) (acp.SessionPromptResult, error, bool) {
		drv.mu.Lock()
		sink := drv.sinks[p.SessionID]
		drv.mu.Unlock()
		sink.OnUpdate(acp.SessionUpdate{SessionUpdate: "usage_update", Used: 1000, Size: 272_000, Call: &acp.TurnUsage{InputTokens: 900, OutputTokens: 100}})
		return acp.SessionPromptResult{StopReason: "end_turn"}, nil, true
	}
	hear(10)
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "codex", Model: "gpt-5.6-luna", Effort: "low", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	id := v.Agents[0].ID
	got := map[string]string{}
	drv.mu.Lock()
	for _, c := range drv.configs {
		for k, v := range c {
			got[k] = v
		}
	}
	drv.mu.Unlock()
	if got["model"] != "gpt-5.6-luna" || got["effort"] != "low" || got["mode"] != "bypass" {
		t.Fatalf("start config %v", got)
	}

	if err := r.Input(ctx, v.ID, id, "go", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn to end", func() bool {
		a, _ := st.GetAgent(ctx, id)
		return a.State != StateWorking
	})
	hear(14)
	a, err := r.AgentView(ctx, v.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Usage.Share5h != 4 || a.Usage.Tokens.Total() != 1000 || a.Account == nil || a.Account.Used5h != 14 || a.Context.Size != 272_000 {
		t.Fatalf("usage %+v account %+v context %+v", a.Usage, a.Account, a.Context)
	}
	rep, err := r.Usage(ctx, "", "")
	if err != nil || len(rep.Windows) != 1 || rep.Windows[0].Minutes != 1440 || rep.Windows[0].Tofu != 4 {
		t.Fatalf("windows %+v %v", rep.Windows, err)
	}

	stop := 20.0
	if _, err := r.SetBudget(ctx, v.ID, id, BudgetPatch{AccountStopPct: &stop}); err != nil {
		t.Fatal(err)
	}
	hear(21)
	if a, _ := st.GetAgent(ctx, id); !a.Stopped {
		t.Fatal("the account's limit must stop it")
	}
}
