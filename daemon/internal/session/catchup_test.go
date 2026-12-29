package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

func newTest(t *testing.T) (*Registry, *mux.Fake, *clock) {
	t.Helper()
	tmp := t.TempDir()
	projRoot := filepath.Join(tmp, "p")
	tDir := filepath.Join(tmp, "transcripts")
	if err := os.MkdirAll(projRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(tmp, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.UpsertProject(ctx, store.Project{ID: "p", Root: projRoot, Source: store.SourceAPI})
	f := mux.NewFake()
	c := &clock{t: time.Unix(1797140000, 0)}
	r := New(Deps{
		Store:       st,
		Mux:         f,
		Device:      "pc",
		APIURL:      "http://127.0.0.1:47800",
		Commands:    map[string]string{"claude": "claude", "agy": "agy", "shell": ""},
		Transcripts: transcript.Dirs{tDir},
		Now:         c.now,
	})
	return r, f, c
}

func TestTriageAndAutoResurface(t *testing.T) {
	r, _, c := newTest(t)
	v, err := r.Create(ctx, CreateOpts{Project: "p", Agent: "claude", Title: "Inbox test"})
	if err != nil {
		t.Fatal(err)
	}
	a := v.Agents[0]
	observe(t, r, c, a.ID, agent.Registered)

	// Pin, snooze, then settle.
	pin, snooze, settled := true, c.t.Unix()+3600, true
	got, err := r.SetTriage(ctx, v.ID, TriagePatch{Pinned: &pin, SnoozedUntil: &snooze})
	if err != nil || !got.Pinned || got.SnoozedUntil != snooze || got.Settled {
		t.Fatalf("pin/snooze: %+v %v", got, err)
	}
	got, err = r.SetTriage(ctx, v.ID, TriagePatch{Settled: &settled})
	if err != nil || !got.Settled || got.SnoozedUntil != 0 {
		t.Fatalf("settle should clear snooze: %+v %v", got, err)
	}

	// Auto-resurface when agent transitions to needs_input.
	observe(t, r, c, a.ID, agent.Prompted, agent.Waiting)
	got, err = r.Get(ctx, v.ID)
	if err != nil || got.Settled {
		t.Fatalf("expected settled=false on needs_input: %+v %v", got, err)
	}

	// Settle again, then auto-resurface on TurnDone (attention=true).
	got, _ = r.SetTriage(ctx, v.ID, TriagePatch{Settled: &settled})
	if !got.Settled {
		t.Fatal("should be settled")
	}
	observe(t, r, c, a.ID, agent.TurnDone)
	got, _ = r.Get(ctx, v.ID)
	if got.Settled {
		t.Fatal("expected settled=false on TurnDone attention")
	}

	// Settle again, then auto-resurface on direct user Input.
	got, _ = r.SetTriage(ctx, v.ID, TriagePatch{Settled: &settled})
	if !got.Settled {
		t.Fatal("should be settled")
	}
	if err := r.Input(ctx, v.ID, a.ID, "hello again", true); err != nil {
		t.Fatal(err)
	}
	got, _ = r.Get(ctx, v.ID)
	if got.Settled {
		t.Fatal("expected settled=false on user Input")
	}

	// Seen clears an expired snooze.
	past := c.t.Unix() - 10
	r.SetTriage(ctx, v.ID, TriagePatch{SnoozedUntil: &past})
	got, err = r.Seen(ctx, v.ID)
	if err != nil || got.SnoozedUntil != 0 {
		t.Fatalf("Seen should clear expired snooze: %+v %v", got, err)
	}
}

func TestAutoSettleMergedWorktree(t *testing.T) {
	r, _, c := newTest(t)
	v, err := r.Create(ctx, CreateOpts{Project: "p", Agent: "claude", Title: "WT task"})
	if err != nil {
		t.Fatal(err)
	}
	a := v.Agents[0]
	// Record a completed handoff on worktree "feat-x" for this session.
	r.keepHandoff(&Handoff{
		ID: "h-wt1", Session: v.ID, From: a.ID, By: "orchestrator", To: a.ID,
		Role: "worker", Kind: "claude", Text: "ship feat-x", State: HandDone,
		Worktree: "feat-x", At: c.t.Unix(), DoneAt: c.t.Unix(),
	})
	// While working, should NOT auto-settle.
	observe(t, r, c, a.ID, agent.Registered, agent.Prompted)
	r.AutoSettleMergedWorktree(ctx, "p", "feat-x")
	got, _ := r.Get(ctx, v.ID)
	if got.Settled {
		t.Fatal("must not auto-settle while agent is working")
	}
	// Once idle with no open handoffs, should auto-settle cleanly.
	observe(t, r, c, a.ID, agent.TurnDone)
	r.AutoSettleMergedWorktree(ctx, "p", "feat-x")
	got, _ = r.Get(ctx, v.ID)
	if !got.Settled {
		t.Fatal("expected session to auto-settle after clean worktree merge")
	}
}

func TestCatchUpDeterministicSummary(t *testing.T) {
	r, _, c := newTest(t)
	proj, err := r.d.Store.GetProject(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	// Create a check script and run it so LatestChecks has a deterministic result.
	if _, err := board.WriteCheck(proj.Root, "01-ok.js", "console.log('ok')\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := board.RunChecks(ctx, proj.Root, proj.Root, ""); err != nil {
		t.Fatal(err)
	}

	// Create a Claude transcript inside the allowed transcript directory.
	tDir := r.d.Transcripts[0]
	if err := os.MkdirAll(tDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tPath := filepath.Join(tDir, "conv-catchup.jsonl")
	lines := "" +
		`{"type":"user","uuid":"u1","timestamp":"2026-01-01T00:00:01Z","message":{"role":"user","content":"Implement sidebar inbox bucketing"}}` + "\n" +
		`{"type":"assistant","uuid":"a1","timestamp":"2026-01-01T00:00:02Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"TodoWrite","input":{"todos":[{"content":"Add migration","status":"completed"},{"content":"Wire UI","status":"in_progress"}]}},{"type":"tool_use","id":"t2","name":"Edit","input":{"file_path":"web/src/lib/inboxSidebar.ts","old_string":"a","new_string":"b"}},{"type":"text","text":"Added the SQLite migration and started wiring Sidebar.svelte."}]}}` + "\n"
	if err := os.WriteFile(tPath, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	v, err := r.Create(ctx, CreateOpts{Project: "p", Agent: "claude", Title: "Inbox flow"})
	if err != nil {
		t.Fatal(err)
	}
	a := v.Agents[0]
	if err := r.Observe(ctx, a.ID, "claude", c.t.Add(time.Second), agent.Batch{
		Conversation: "conv-catchup",
		Transcript:   tPath,
		Switch:       true,
		Events:       []agent.Event{{Type: agent.TurnDone}},
	}); err != nil {
		t.Fatal(err)
	}

	cu, err := r.CatchUp(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cu.LastRequest != "Implement sidebar inbox bucketing" {
		t.Fatalf("last request: %q", cu.LastRequest)
	}
	if cu.LastReply != "Added the SQLite migration and started wiring Sidebar.svelte." {
		t.Fatalf("last reply: %q", cu.LastReply)
	}
	if cu.PlanDone != 1 || cu.PlanTotal != 2 {
		t.Fatalf("plan progress: %d/%d", cu.PlanDone, cu.PlanTotal)
	}
	if len(cu.Files) == 0 || cu.Files[0] != "web/src/lib/inboxSidebar.ts" {
		t.Fatalf("files: %+v", cu.Files)
	}
	if cu.Checks == nil || !cu.Checks.HasRun || !cu.Checks.Passed || cu.Checks.PassedCnt != 1 {
		t.Fatalf("checks: %+v", cu.Checks)
	}
}

func TestReviewLoopCapEnforcement(t *testing.T) {
	r, f, c := newTest(t)
	cap2 := 2
	tm := &store.Team{
		ClaudeAuto:     true,
		MaxReviewLoops: &cap2,
		Members: []store.Member{
			{Role: "orchestrator", Kind: "claude"},
			{Role: "reviewer", Kind: "agy"},
		},
	}
	v, err := r.Create(ctx, CreateOpts{Project: "p", Title: "Review cap", Team: tm})
	if err != nil {
		t.Fatal(err)
	}
	orch := v.Agents[0]
	key := keyOf(t, f, orch)
	observe(t, r, c, orch.ID, agent.Registered)

	// Rounds 1 and 2 deliver normally and complete.
	var revID string
	for round := 1; round <= 2; round++ {
		h, err := r.Ask(ctx, orch.ID, key, "reviewer", "Check round")
		if err != nil {
			t.Fatalf("round %d ask: %v", round, err)
		}
		if h.State == HandApproval {
			t.Fatalf("round %d should not hit cap yet: %+v", round, h)
		}
		revID = h.To
		observe(t, r, c, revID, agent.Registered)
		typed(t, f, agentOf(t, r, v.ID, revID), "Check round")
		observe(t, r, c, revID, agent.Prompted, agent.TurnDone)
	}

	// Round 3 exceeds max_review_loops=2 -> held in HandApproval with reason review_cap.
	h3, err := r.Ask(ctx, orch.ID, key, "reviewer", "Check round 3")
	if err != nil {
		t.Fatalf("round 3 ask: %v", err)
	}
	if h3.State != HandApproval || h3.Reason != ReasonReviewCap {
		t.Fatalf("expected HandApproval + review_cap on round 3, got state=%q reason=%q", h3.State, h3.Reason)
	}

	// Approving lets round 3 run and clears ReasonReviewCap.
	h3App, err := r.Approve(ctx, v.ID, h3.ID, true, "")
	if err != nil {
		t.Fatalf("approve round 3: %v", err)
	}
	if h3App.State == HandApproval || h3App.Reason == ReasonReviewCap {
		t.Fatalf("approved handoff should proceed: %+v", h3App)
	}
	observe(t, r, c, revID, agent.Prompted, agent.TurnDone)

	// A new user Input resets the review-loop counter for a fresh user turn.
	c.t = c.t.Add(2 * time.Second)
	if err := r.Input(ctx, v.ID, orch.ID, "User says try again", true); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Second)
	h4, err := r.Ask(ctx, orch.ID, key, "reviewer", "Fresh round after user")
	if err != nil {
		t.Fatal(err)
	}
	if h4.State == HandApproval {
		t.Fatalf("expected fresh round after user input to pass without review_cap: %+v", h4)
	}
}
