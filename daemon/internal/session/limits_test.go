package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func (r *Registry) testShare(t *testing.T, id string, share float64) {
	t.Helper()
	ctx := context.Background()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.d.Store.PutUsage(ctx, store.Usage{AgentID: id, Use: store.Use{Share5h: share}}); err != nil {
		t.Fatal(err)
	}
	if err := r.checkBudget(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := r.checkSessions(ctx, map[string]bool{id: true}); err != nil {
		t.Fatal(err)
	}
}

func isStopped(t *testing.T, st *store.Store, id string) bool {
	t.Helper()
	a, err := st.GetAgent(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return a.Stopped
}

func TestSessionLimitAddsItsAgentsUp(t *testing.T) {
	ctx := context.Background()
	r, _, _, st := newACPRegistry(t)
	resets := time.Now().Add(4 * time.Hour)
	r.testReading(t, reading("claude", 40, resets))
	r.testReading(t, reading("agy-gemini", 40, resets))
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude", Limits: &store.SessionLimits{SessionStopPct: 20}})
	if err != nil {
		t.Fatal(err)
	}
	add := func(kind string) string {
		a, err := r.AddAgent(ctx, v.ID, AddOpts{Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	one, two, gone, agy := v.Agents[0].ID, add("claude"), add("claude"), add("agy")
	other, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}

	r.testShare(t, agy, 15) // another subscription: it doesn't add to Claude's
	r.testShare(t, other.Agents[0].ID, 19)
	r.testShare(t, gone, 6)
	if _, err := r.KillAgent(ctx, v.ID, gone); err != nil { // its work still counts
		t.Fatal(err)
	}
	r.testShare(t, one, 7)
	if isStopped(t, st, one) || isStopped(t, st, two) {
		t.Fatal("stopped below the limit")
	}
	r.testShare(t, one, 14)
	if !isStopped(t, st, one) || !isStopped(t, st, two) || isStopped(t, st, agy) || isStopped(t, st, other.Agents[0].ID) {
		t.Fatal("all of the session's Claude agents must stop, and only those")
	}
	a, err := r.AgentView(ctx, v.ID, two)
	if err != nil || a.Account == nil || a.Account.Session5h != 20 || a.Budget.SessionStopPct != 20 {
		t.Fatalf("%+v %+v %v", a.Account, a.Budget, err)
	}
	if err := r.Input(ctx, v.ID, two, "hi", true); err == nil || !strings.Contains(err.Error(), "session 5h limit 20%") {
		t.Fatalf("the refusal must name the limit: %v", err)
	}

	up := 30.0
	if _, err := r.SetLimits(ctx, v.ID, LimitsPatch{SessionStopPct: &up}); err != nil || isStopped(t, st, one) || isStopped(t, st, two) {
		t.Fatalf("raising it must let them go on: %v", err)
	}
	r.testShare(t, one, 25)
	if !isStopped(t, st, two) {
		t.Fatal("expected them stopped again")
	}
	r.testReading(t, reading("claude", 1, resets.Add(5*time.Hour))) // a new window
	if isStopped(t, st, one) || isStopped(t, st, two) {
		t.Fatal("a new window must let them go on")
	}
}

func TestWeekCapOfTheAccount(t *testing.T) {
	ctx := context.Background()
	r, _, _, st := newACPRegistry(t)
	def := store.Budget{AccountWeekStopPct: 90}
	r.d.Budget = func() store.Budget { return def }
	resets := time.Now().Add(72 * time.Hour)
	week := func(used float64) []agent.Quota {
		return []agent.Quota{{Pool: "claude", Window: agent.WindowWeek, Used: used, Resets: resets.Unix()}}
	}
	r.testReading(t, week(80))
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	id := v.Agents[0].ID
	r.testReading(t, week(89))
	if isStopped(t, st, id) {
		t.Fatal("stopped below the cap")
	}
	r.testReading(t, week(91))
	if !isStopped(t, st, id) {
		t.Fatal("the device's cap must stop it")
	}
	r.mu.Lock()
	x, _ := st.GetSession(ctx, v.ID)
	a, _ := st.GetAgent(ctx, id)
	cfg := settings.Fallback{Rules: []settings.FallbackRule{{FromKind: "claude", Chain: []settings.FallbackTarget{{Kind: "claude", Model: "haiku"}, {Kind: "agy"}}}}}
	cand, ok := r.pickRelayCandidateLocked(ctx, x, a, cfg, false)
	r.mu.Unlock()
	if !ok || cand.Kind != "agy" {
		t.Fatalf("a backup on the same spent week is no use: %+v %v", cand, ok)
	}

	off := 0.0
	if _, err := r.SetLimits(ctx, v.ID, LimitsPatch{AccountWeekStopPct: &off}); err != nil || isStopped(t, st, id) {
		t.Fatalf("a session can turn it off: %v", err)
	}
	if _, err := r.SetLimits(ctx, v.ID, LimitsPatch{Default: true}); err != nil || !isStopped(t, st, id) {
		t.Fatalf("back to the device's: %v", err)
	}
	def.AccountWeekStopPct = 95
	if r.RecheckBudgets(ctx); isStopped(t, st, id) {
		t.Fatal("raising the default must let it go on")
	}
	bad := -1.0
	if _, err := r.SetLimits(ctx, v.ID, LimitsPatch{SessionStopPct: &bad}); err == nil {
		t.Fatal("expected a bad request")
	}
}
