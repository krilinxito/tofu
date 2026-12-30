package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func newACPRegistry(t *testing.T) (*Registry, *mockACPDriver, *mux.Fake, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.UpsertProject(context.Background(), store.Project{ID: "p1", Name: "p1", Root: t.TempDir(), Source: "local"}); err != nil {
		t.Fatal(err)
	}
	drv, f := newMockACPDriver(), mux.NewFake()
	r := New(Deps{
		Store: st, Mux: f, Device: "pc", DataDir: dir, TofuExe: "tofu.exe",
		Commands:      map[string]string{"claude": "claude", "agy": "agy"},
		Runtime:       func() settings.RuntimeSettings { return settings.RuntimeSettings{Agy: settings.RuntimeACP} },
		StartACP:      func(context.Context, string) (acp.Driver, error) { return drv, nil },
		FetchAgyUsage: func(context.Context) ([]byte, error) { return []byte("{}"), nil },
	})
	t.Cleanup(r.CloseACP)
	return r, drv, f, st
}

// blockTurns makes every turn last until it is cancelled or the test ends.
func blockTurns(t *testing.T, drv *mockACPDriver) {
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	drv.promptHook = func(ctx context.Context, _ acp.SessionPromptParams) (acp.SessionPromptResult, error, bool) {
		select {
		case <-stop:
		case <-ctx.Done():
		}
		return acp.SessionPromptResult{StopReason: "end_turn"}, nil, true
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting: %s", what)
}

func (m *mockACPDriver) cancelCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cancels)
}

// askPerms opens n permission requests at once, in order.
func askPerms(t *testing.T, r *Registry, a store.Agent, n int) []chan acp.PermissionOutcome {
	t.Helper()
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	var out []chan acp.PermissionOutcome
	for i := range n {
		c := make(chan acp.PermissionOutcome, 1)
		go func() {
			c <- s.OnPermission(context.Background(), acp.RequestPermissionParams{
				ToolCall: acp.SessionUpdate{ToolCallID: "same", Title: "go test"},
				Options: []acp.PermissionOption{
					{OptionID: "allow", Name: "Allow", Kind: "allow_once"},
					{OptionID: "deny", Name: "Deny", Kind: "reject_once"},
				},
			})
		}()
		out = append(out, c)
		eventually(t, "permission to open", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return len(s.pending) == i+1
		})
	}
	eventually(t, "needs_input", func() bool {
		cur, _ := r.d.Store.GetAgent(context.Background(), a.ID)
		return cur.State == StateNeedsInput
	})
	return out
}

func outcome(t *testing.T, c chan acp.PermissionOutcome) acp.PermissionOutcome {
	t.Helper()
	select {
	case o := <-c:
		return o
	case <-time.After(5 * time.Second):
		t.Fatal("permission request left without an answer")
		return acp.PermissionOutcome{}
	}
}

func TestACPSimultaneousPermissions(t *testing.T) {
	ctx := context.Background()
	r, _, _, st := newACPRegistry(t)
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "agy"})
	if err != nil {
		t.Fatal(err)
	}
	a := v.Agents[0]

	cs := askPerms(t, r, a, 2)
	first, _ := r.promptACP(a)
	next, err := r.answerACP(ctx, a, Answer{ID: first.ID, Option: 0})
	if err != nil || next == nil || next.ID == first.ID {
		t.Fatalf("expected the second dialog next, got %+v %v", next, err)
	}
	if o := outcome(t, cs[0]); o.OptionID != "allow" {
		t.Fatalf("first: %+v", o)
	}
	// Tapping the first dialog twice must not answer the second.
	if _, err := r.answerACP(ctx, a, Answer{ID: first.ID, Option: 0}); err == nil {
		t.Fatal("a stale answer was accepted")
	}
	if cur, _ := st.GetAgent(ctx, a.ID); cur.State != StateNeedsInput {
		t.Fatalf("still one dialog open, but the agent is %s", cur.State)
	}
	if _, err := r.answerACP(ctx, a, Answer{ID: next.ID, Option: 1}); err != nil {
		t.Fatal(err)
	}
	if o := outcome(t, cs[1]); o.OptionID != "deny" {
		t.Fatalf("second: %+v", o)
	}
	eventually(t, "working again", func() bool {
		cur, _ := st.GetAgent(ctx, a.ID)
		return cur.State == StateWorking
	})

	cs = askPerms(t, r, a, 2)
	if err := r.cancelACP(ctx, a); err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if o := outcome(t, c); o.Outcome != "cancelled" {
			t.Fatalf("cancel: %+v", o)
		}
	}
}

func TestCancelHandoffStopsACPWorker(t *testing.T) {
	ctx := context.Background()
	r, drv, f, st := newACPRegistry(t)
	blockTurns(t, drv)
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Team: &store.Team{Members: []store.Member{
		{Role: store.Orchestrator, Kind: "claude"}, {Role: "coder", Kind: "agy", Max: 1},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	lead := v.Agents[0]
	key := keyOf(t, f, lead)
	h, err := r.Ask(ctx, lead.ID, key, "coder", "do it")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "worker to start", func() bool {
		w, _ := st.GetAgent(ctx, h.To)
		return w.State == StateWorking
	})
	if _, err := r.CancelHandoff(ctx, lead.ID, key, h.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session/cancel", func() bool { return drv.cancelCount() == 1 })
}

// checkBudget runs with r.mu held; cancelling the turn there used to take it
// again and freeze the daemon.
func TestBudgetStopsWorkingACPAgent(t *testing.T) {
	ctx := context.Background()
	r, drv, _, st := newACPRegistry(t)
	blockTurns(t, drv)
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "agy"})
	if err != nil {
		t.Fatal(err)
	}
	a := v.Agents[0]
	if err := r.Input(ctx, v.ID, a.ID, "go", true); err != nil {
		t.Fatal(err)
	}
	u := store.Usage{AgentID: a.ID}
	u.Share5h = 40
	if err := st.PutUsage(ctx, u); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		stop := 30.0
		_, err := r.SetBudget(ctx, v.ID, a.ID, BudgetPatch{StopPct: &stop})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the registry is deadlocked")
	}
	eventually(t, "session/cancel", func() bool { return drv.cancelCount() == 1 })
	if cur, _ := st.GetAgent(ctx, a.ID); !cur.Stopped {
		t.Fatal("not stopped at its budget")
	}
}
