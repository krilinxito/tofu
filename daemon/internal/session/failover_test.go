package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestFactoryProviderFailoverAndSafeReset(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir() + "/tofu.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 22, 23, 0, 0, 0, time.UTC)
	fakeMux := mux.NewFake()
	reg := New(Deps{
		Store: st,
		Mux:   fakeMux,
		Now:   func() time.Time { return now },
		Commands: map[string]string{
			"claude": "claude",
			"agy":    "agy",
		},
	})

	if err := st.UpsertProject(ctx, store.Project{ID: "demo", Name: "Demo", Root: t.TempDir(), CreatedAt: now.Unix()}); err != nil {
		t.Fatal(err)
	}
	cap65 := 65.0
	cap80 := 80.0
	sess := store.Session{
		ID:        NewULID(now),
		ProjectID: "demo",
		Title:     "Nightly Factory",
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
		Factory:   &store.FactoryConfig{Enabled: true, QuietNight: true, ClaudeCapPct: 65, AgyCapPct: 80},
		Team: &store.Team{
			Members: []store.Member{
				{Role: "orchestrator", Kind: "claude", StopPct: &cap65},
				{Role: "coder", Kind: "agy", ReportsTo: "orchestrator", StopPct: &cap80},
			},
		},
	}
	if err := st.InsertSession(ctx, sess); err != nil {
		t.Fatal(err)
	}

	agClaude := store.Agent{
		ID: NewULID(now), SessionID: sess.ID, Kind: "claude", Role: "orchestrator",
		State: StateWorking, MuxSession: "tofu-demo-cc", MuxWindow: "cc", MuxPane: "%1",
		StopPct: &cap65, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}
	agNeon := store.Agent{
		ID: NewULID(now.Add(time.Second)), SessionID: sess.ID, Kind: "agy", Role: "coder",
		State: StateIdle, MuxSession: "tofu-demo-agy", MuxWindow: "agy", MuxPane: "%2",
		StopPct: &cap80, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}
	if err := st.InsertAgent(ctx, agClaude); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertAgent(ctx, agNeon); err != nil {
		t.Fatal(err)
	}
	_, _ = fakeMux.NewSession(ctx, mux.NewSessionOpts{Session: agClaude.MuxSession, Window: agClaude.MuxWindow, Cwd: t.TempDir()})
	_, _ = fakeMux.NewSession(ctx, mux.NewSessionOpts{Session: agNeon.MuxSession, Window: agNeon.MuxWindow, Cwd: t.TempDir()})

	// Record 5h quota window with reset in 2 hours and 70% share for Claude (past 65% cap).
	resetAt := now.Add(2 * time.Hour).Unix()
	if err := st.AddQuota(ctx, agent.Quota{Pool: "claude", Window: agent.Window5h, Used: 70, Resets: resetAt}, now.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := st.PutUsage(ctx, store.Usage{AgentID: agClaude.ID, Owner: "", Share5h: 70}); err != nil {
		t.Fatal(err)
	}

	// 1. Trigger budget check -> Claude pauses, Mailbox gets failover broadcast, idle Neon gets 1-time nudge.
	reg.mu.Lock()
	if err := reg.checkBudget(ctx, agClaude.ID); err != nil {
		reg.mu.Unlock()
		t.Fatal(err)
	}
	// Calling checkBudget a second time must not duplicate the failover notice.
	if err := reg.checkBudget(ctx, agClaude.ID); err != nil {
		reg.mu.Unlock()
		t.Fatal(err)
	}
	reg.mu.Unlock()

	gotClaude, err := st.GetAgent(ctx, agClaude.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !gotClaude.Stopped {
		t.Fatalf("expected claude to be stopped past 65%% cap")
	}

	msgs, err := st.ListTeamMessages(ctx, sess.ID, "all", false, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].From != "tofu" || !strings.Contains(msgs[0].Body, "Provider paused: orchestrator (claude)") || !strings.Contains(msgs[0].Body, "coder") {
		t.Fatalf("unexpected failover mailbox messages: %+v", msgs)
	}

	// Wait briefly for the async sibling nudge goroutine to deliver into fakeMux.
	typed(t, fakeMux, agNeon, "[Tofu Failover]")
	typed(t, fakeMux, agNeon, "tofu tasks ready")

	// Claude must NOT have received any auto-typed prompt text (only Escape key).
	if p, _ := fakeMux.Get(agClaude.MuxSession); strings.Contains(strings.Join(p.Input, "\n"), "text:") {
		t.Fatalf("expected paused claude to receive no text, got %v", p.Input)
	}

	// 2. Advance clock past 5h reset -> expireWindows unlocks Claude and posts "Quota reset" in Mailbox,
	//    and strictly NEVER auto-types into Claude (Option A).
	now = now.Add(3 * time.Hour)
	reg.mu.Lock()
	if err := reg.expireWindows(ctx, now); err != nil {
		reg.mu.Unlock()
		t.Fatal(err)
	}
	reg.mu.Unlock()

	gotClaude, err = st.GetAgent(ctx, agClaude.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotClaude.Stopped {
		t.Fatalf("expected claude to unlock after 5h window reset")
	}
	if p, _ := fakeMux.Get(agClaude.MuxSession); strings.Contains(strings.Join(p.Input, "\n"), "text:") {
		t.Fatalf("Option A violation: claude must NOT be auto-prompted on quota reset, got %v", p.Input)
	}

	msgs, err = st.ListTeamMessages(ctx, sess.ID, "all", false, 10)
	if err != nil {
		t.Fatal(err)
	}
	foundReset := false
	for _, m := range msgs {
		if m.From == "tofu" && strings.Contains(m.Body, "Quota reset: orchestrator (claude)") {
			foundReset = true
		}
	}
	if !foundReset {
		t.Fatalf("expected Quota reset mailbox notice, got %+v", msgs)
	}
}

func TestSwitchSessionCoPilotToFactoryAndBack(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir() + "/tofu.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	if err := st.UpsertProject(ctx, store.Project{ID: "proj", Name: "proj", Root: t.TempDir(), Source: "api", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 1, 22, 0, 0, 0, time.UTC)
	reg := New(Deps{
		Store:    st,
		Mux:      mux.NewFake(),
		Commands: map[string]string{"claude": "claude", "agy": "agy"},
		Now:      func() time.Time { return now },
	})

	sess := store.Session{
		ID:        NewULID(now),
		ProjectID: "proj",
		Title:     "Interactive Setup",
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
		Team: &store.Team{
			Members: []store.Member{
				{Role: "orchestrator", Kind: "claude"},
				{Role: "coder", Kind: "agy", ReportsTo: "orchestrator"},
			},
		},
	}
	if err := st.InsertSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertAgent(ctx, store.Agent{
		ID: "ag-c", SessionID: sess.ID, Kind: "claude", Role: "orchestrator",
		State: StateIdle, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertAgent(ctx, store.Agent{
		ID: "ag-a", SessionID: sess.ID, Kind: "agy", Role: "coder",
		State: StateIdle, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Co-Pilot -> Factory mid-session applies Sleep Safe caps to running agents & team members.
	v, err := reg.SetFactory(ctx, sess.ID, &store.FactoryConfig{
		Enabled:      true,
		VerifyCmd:    "pnpm test",
		QuietNight:   true,
		ClaudeCapPct: 65,
		AgyCapPct:    80,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Factory == nil || !v.Factory.Enabled || v.Factory.VerifyCmd != "pnpm test" || !v.Factory.QuietNight {
		t.Fatalf("expected active Factory config, got %+v", v.Factory)
	}
	agC, _ := st.GetAgent(ctx, "ag-c")
	agA, _ := st.GetAgent(ctx, "ag-a")
	if agC.StopPct == nil || *agC.StopPct != 65 {
		t.Fatalf("expected claude cap 65, got %v", agC.StopPct)
	}
	if agA.StopPct == nil || *agA.StopPct != 80 {
		t.Fatalf("expected agy cap 80, got %v", agA.StopPct)
	}
	if v.Team == nil || v.Team.Members[0].StopPct == nil || *v.Team.Members[0].StopPct != 65 || v.Team.Members[1].StopPct == nil || *v.Team.Members[1].StopPct != 80 {
		t.Fatalf("expected team member caps updated, got %+v", v.Team)
	}

	// 2. Factory -> Co-Pilot mid-session clears Factory cleanly while preserving running agents.
	v2, err := reg.SetFactory(ctx, sess.ID, &store.FactoryConfig{Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if v2.Factory != nil {
		t.Fatalf("expected Factory cleared on switch to Co-Pilot, got %+v", v2.Factory)
	}
	if len(v2.Agents) != 2 {
		t.Fatalf("expected both agents preserved, got %d", len(v2.Agents))
	}

	// 3. Ended session refuses mode switch.
	gotSess, _ := st.GetSession(ctx, sess.ID)
	gotSess.EndedAt = now.Unix()
	_ = st.UpdateSession(ctx, gotSess)
	if _, err := reg.SetFactory(ctx, sess.ID, &store.FactoryConfig{Enabled: true}); err == nil {
		t.Fatalf("expected error switching ended session")
	}
}
