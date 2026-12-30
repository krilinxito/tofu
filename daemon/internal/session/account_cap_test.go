package session

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
	"github.com/krilinxito/tofu/daemon/internal/usage"
)

func reading(pool string, used float64, resets time.Time) []agent.Quota {
	return []agent.Quota{{Pool: pool, Window: agent.Window5h, Used: used, Resets: resets.Unix()}}
}

func (r *Registry) testReading(t *testing.T, q []agent.Quota) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.accountReading(context.Background(), q, r.d.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestFactoryCapIsForTheWholeAccount(t *testing.T) {
	ctx := context.Background()
	r, _, _, st := newACPRegistry(t)
	resets := time.Now().Add(4 * time.Hour)
	r.testReading(t, reading("claude", 10, resets))
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude", Factory: &store.FactoryConfig{Enabled: true, ClaudeCapPct: 65}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	id := v.Agents[0].ID
	stopped := func(id string) bool {
		a, err := st.GetAgent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.Stopped
	}

	r.testReading(t, reading("claude", 64, resets))
	if stopped(id) {
		t.Fatal("stopped below the cap")
	}
	// Used by others, e.g. outside Tofu: it counts all the same.
	r.testReading(t, reading("claude", 66, resets))
	if !stopped(id) || stopped(other.Agents[0].ID) {
		t.Fatal("only the Factory session's agent must stop")
	}
	a, err := r.AgentView(ctx, v.ID, id)
	if err != nil || a.Account == nil || a.Account.Used5h != 66 || a.Budget.AccountStopPct != 65 {
		t.Fatalf("view: %+v %+v %v", a.Account, a.Budget, err)
	}

	up := 80.0
	if a, err = r.SetBudget(ctx, v.ID, id, BudgetPatch{AccountStopPct: &up}); err != nil || a.Stopped {
		t.Fatalf("raising the cap must let it go on: %v %v", a.Stopped, err)
	}
	// Setting the session's cap again wins over the agent's.
	if _, err := r.SetFactory(ctx, v.ID, &store.FactoryConfig{Enabled: true, ClaudeCapPct: 60}); err != nil || !stopped(id) {
		t.Fatalf("a lower cap must stop it at once: %v", err)
	}
	if _, err := r.SetFactory(ctx, v.ID, nil); err != nil || stopped(id) {
		t.Fatalf("leaving Factory must let it go on: %v", err)
	}
	if _, err := r.SetFactory(ctx, v.ID, &store.FactoryConfig{Enabled: true, ClaudeCapPct: 60}); err != nil || !stopped(id) {
		t.Fatal("expected it stopped again", err)
	}
	r.testReading(t, reading("claude", 1, resets.Add(5*time.Hour))) // a new window
	if stopped(id) {
		t.Fatal("a new window must let it go on")
	}
}

func TestResumeForgetsSharesOfOldWindows(t *testing.T) {
	ctx := context.Background()
	r, _, _, st := newACPRegistry(t)
	now := time.Now()
	r.testReading(t, reading("claude", 40, now.Add(3*time.Hour))) // began 2 hours ago
	for _, c := range []struct {
		ended time.Time
		want  float64
	}{{now.Add(-time.Hour), 28}, {now.Add(-3 * time.Hour), 0}} {
		v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		a := v.Agents[0]
		a.EndedAt, a.Stopped = c.ended.Unix(), true
		if err := st.PutUsage(ctx, store.Usage{AgentID: a.ID, Use: store.Use{Share5h: 28, ShareWeek: 3}}); err != nil {
			t.Fatal(err)
		}
		stop := 20.0
		a.StopPct = &stop
		r.mu.Lock()
		err = r.forgetOldShares(ctx, &a)
		r.mu.Unlock()
		rows, _ := st.AgentUsage(ctx, a.ID)
		if err != nil || len(rows) != 1 || rows[0].Share5h != c.want || rows[0].ShareWeek != 3 || a.Stopped != (c.want > 0) {
			t.Fatalf("ended %s: %+v stopped=%v %v", c.ended, rows, a.Stopped, err)
		}
	}
}

// An Antigravity turn reports its tokens when it ends. Until then its work is
// estimated, so a rise isn't all charged to whoever finished first, and a cap
// stops a long turn.
func TestRiseDuringOpenACPTurn(t *testing.T) {
	ctx := context.Background()
	r, drv, _, _ := newACPRegistry(t)
	r.d.Transcripts = transcript.Dirs{filepath.Join(r.d.DataDir, "acp-transcripts")}
	var skew atomic.Int64
	r.d.Now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	release := make(chan struct{}, 1)
	t.Cleanup(func() { close(release) })
	drv.promptHook = func(ctx context.Context, p acp.SessionPromptParams) (acp.SessionPromptResult, error, bool) {
		if p.Prompt[0].Text == "short" {
			<-release
			return acp.SessionPromptResult{StopReason: "end_turn", Usage: &acp.TurnUsage{InputTokens: 10_000}}, nil, true
		}
		<-ctx.Done()
		return acp.SessionPromptResult{}, ctx.Err(), true
	}
	resets := time.Now().Add(4 * time.Hour)
	r.testReading(t, reading("agy-gemini", 0, resets))
	start := func(text string) store.Agent {
		v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "agy"})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Input(ctx, v.ID, v.Agents[0].ID, text, true); err != nil {
			t.Fatal(err)
		}
		return v.Agents[0]
	}
	view := func(a store.Agent) store.Agent {
		v, err := r.AgentView(ctx, a.SessionID, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	long, short := start("long"), start("short")
	skew.Store(int64(100 * time.Second))
	release <- struct{}{}
	eventually(t, "the short turn to end", func() bool { return view(short).State == StateIdle })
	skew.Store(int64(300 * time.Second)) // the long one worked three times as long
	r.testReading(t, reading("agy-gemini", 20, resets))

	l, s := view(long).Usage.Share5h, view(short).Usage.Share5h
	if l < 14 || l > 16 || s < 4 || s > 6 {
		t.Fatalf("a rise of 20 split as long=%.1f short=%.1f, want about 15 and 5", l, s)
	}
	if n := drv.cancelCount(); n != 0 {
		t.Fatalf("cancelled %d turns too early", n)
	}
	r.testReading(t, reading("agy-gemini", 45, resets)) // 30 % is not set here, so set one now
	stop := 30.0
	if a, err := r.SetBudget(ctx, long.SessionID, long.ID, BudgetPatch{StopPct: &stop}); err != nil || !a.Stopped {
		t.Fatalf("the long turn is past its cap: %+v %v", a.Usage, err)
	}
	eventually(t, "session/cancel", func() bool { return drv.cancelCount() == 1 })
}

func TestWaitingForTheUserIsNotWork(t *testing.T) {
	now := time.Unix(1000, 0)
	r := &Registry{d: Deps{Now: func() time.Time { return now }}}
	s := &acpSession{reg: r, turnActive: true}
	step := func(d time.Duration, pending []*pendingACPPerm) {
		now = now.Add(d)
		s.pending = pending
		s.clockLocked()
	}
	s.clockLocked()
	step(10*time.Second, []*pendingACPPerm{{}}) // asks
	step(time.Hour, nil)                        // answered an hour later
	step(5*time.Second, nil)
	if s.worked != 15*time.Second {
		t.Fatalf("worked %s, want 15s", s.worked)
	}
}

// A reading asked for too early is put off, not dropped.
func TestAgyUsageIsReadAgain(t *testing.T) {
	r, _, _, _ := newACPRegistry(t)
	var reads atomic.Int32
	r.d.FetchAgyUsage = func(context.Context) ([]byte, error) { reads.Add(1); return []byte("{}"), nil }
	var skew atomic.Int64
	r.d.Now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	r.agyUsageMu.Lock()
	r.lastAgyUsage = time.Now().Add(-agyUsageMinRefresh + 300*time.Millisecond)
	r.agyUsageMu.Unlock()
	r.requestAgyUsage()
	r.requestAgyUsage()
	if reads.Load() != 0 {
		t.Fatal("read too early")
	}
	eventually(t, "the reading", func() bool { return reads.Load() == 1 })
}

func TestUsageReportSplitsTheAccount(t *testing.T) {
	ctx := context.Background()
	r, _, _, st := newACPRegistry(t)
	now := time.Now()
	r.testReading(t, reading("claude", 50, now.Add(3*time.Hour)))
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(id string, share float64) {
		if err := st.PutUsage(ctx, store.Usage{AgentID: id, Use: store.Use{Share5h: share}}); err != nil {
			t.Fatal(err)
		}
	}
	put(v.Agents[0].ID, 12)
	for i, ended := range []time.Duration{-time.Hour, -4 * time.Hour} { // the second, in the window before
		id := fmt.Sprintf("ended-%d", i)
		if err := st.InsertAgent(ctx, store.Agent{ID: id, SessionID: v.ID, Kind: "claude", State: StateEnded, EndedAt: now.Add(ended).Unix()}); err != nil {
			t.Fatal(err)
		}
		put(id, 7)
	}
	rep, err := r.Usage(ctx, "", "")
	if err != nil || len(rep.Windows) != 1 || !near(rep.Windows[0].Tofu, 19) || rep.Windows[0].Used != 50 {
		t.Fatalf("want 19 of 50 used by Tofu: %+v %v", rep.Windows, err)
	}
}

func TestTrackerEstimates(t *testing.T) {
	now := time.Now()
	a, b := usage.Key{Agent: "a"}, usage.Key{Agent: "b"}
	tr := usage.NewTracker()
	q := func(used float64) agent.Quota {
		return agent.Quota{Pool: "p", Window: agent.Window5h, Used: used, Resets: now.Add(time.Hour).Unix()}
	}
	tr.Know(q(0), now)
	tr.Estimate("p", a, 100, now)
	tr.Work("p", b, 100, now)
	if s, _ := tr.Read(q(10), now); !near(s[a], 5) || !near(s[b], 5) {
		t.Fatalf("estimated: %v", s)
	}
	tr.Work("p", a, 130, now) // 100 of it was already charged
	tr.Work("p", b, 30, now)
	if s, _ := tr.Read(q(20), now); !near(s[a], 5) || !near(s[b], 5) {
		t.Fatalf("the rest: %v", s)
	}
}
