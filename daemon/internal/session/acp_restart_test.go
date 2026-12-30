package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
)

// restart stops r like the daemon does, and gives a registry over the same
// store and data, whose agent process starts as start says.
func restart(t *testing.T, r *Registry, start func() (acp.Driver, error)) *Registry {
	t.Helper()
	r.CloseACP()
	d := r.d
	d.StartACP = func(context.Context, string) (acp.Driver, error) { return start() }
	next := New(d)
	t.Cleanup(next.CloseACP)
	return next
}

func liveACP(t *testing.T, r *Registry) View {
	t.Helper()
	v, err := r.Create(ctx, CreateOpts{Project: "p1", Agent: "agy", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func resumed(r *Registry, id string) bool {
	a, err := r.d.Store.GetAgent(ctx, id)
	r.mu.Lock()
	defer r.mu.Unlock()
	return err == nil && a.EndedAt == 0 && r.acpSessions[id] != nil
}

func TestRestartResumesACPAgents(t *testing.T) {
	r, drv, _, st := newACPRegistry(t)
	// Like the real client: a turn fails when its process is closed.
	cut := make(chan struct{})
	drv.promptHook = func(context.Context, acp.SessionPromptParams) (acp.SessionPromptResult, error, bool) {
		<-drv.done
		defer close(cut)
		return acp.SessionPromptResult{}, acp.ErrClosed, true
	}
	busy, idle, killed := liveACP(t, r).Agents[0], liveACP(t, r).Agents[0], liveACP(t, r).Agents[0]
	if err := r.Input(ctx, busy.SessionID, busy.ID, "long work", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn to start", func() bool {
		a, _ := st.GetAgent(ctx, busy.ID)
		return a.State == StateWorking
	})
	if _, err := r.KillAgent(ctx, killed.SessionID, killed.ID); err != nil {
		t.Fatal(err)
	}

	drv2 := newMockACPDriver()
	next := restart(t, r, func() (acp.Driver, error) { return drv2, nil })
	// What the old process says while it dies must not end or fail the agent.
	<-cut
	time.Sleep(100 * time.Millisecond)
	if a, _ := st.GetAgent(ctx, busy.ID); a.EndedAt != 0 || a.State != StateWorking {
		t.Fatalf("stopping the daemon changed the agent: %+v", a)
	}
	if err := next.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both agents to go on", func() bool { return resumed(next, busy.ID) && resumed(next, idle.ID) })
	eventually(t, "the cut turn to be told", func() bool {
		a, _ := st.GetAgent(ctx, busy.ID)
		return a.Attention
	})

	b, _ := st.GetAgent(ctx, busy.ID)
	if b.State != StateIdle || b.Conversation != busy.Conversation || b.Mode != "bypass" {
		t.Fatalf("resumed agent: %+v", b)
	}
	if text, _ := os.ReadFile(b.Transcript); strings.Count(string(text), cutTurnNote) != 1 {
		t.Fatalf("transcript: %s", text)
	}
	i, _ := st.GetAgent(ctx, idle.ID)
	if text, _ := os.ReadFile(i.Transcript); i.Attention || strings.Contains(string(text), cutTurnNote) {
		t.Fatal("an idle agent lost no turn")
	}
	if x, _ := st.GetSession(ctx, busy.SessionID); x.EndedAt != 0 {
		t.Fatal("the session stayed ended")
	}
	if resumed(next, killed.ID) {
		t.Fatal("an agent the user ended came back")
	}
	drv2.mu.Lock()
	defer drv2.mu.Unlock()
	if len(drv2.prompts) != 0 {
		t.Fatalf("Tofu wrote to the agents by itself: %q", drv2.prompts)
	}
}

func TestRestartWithoutTheAgentsProcess(t *testing.T) {
	r, _, f, st := newACPRegistry(t)
	a := liveACP(t, r).Agents[0]
	tried := make(chan struct{}, 10)
	next := restart(t, r, func() (acp.Driver, error) {
		tried <- struct{}{}
		return nil, errors.New("not installed")
	})
	for range 3 {
		if err := next.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	<-tried
	got, err := st.GetAgent(ctx, a.ID)
	if err != nil || got.EndedAt == 0 || !resumable(got) {
		t.Fatalf("should stay ended and resumable: %+v, %v", got, err)
	}
	if n := len(tried); n != 0 {
		t.Fatalf("tried %d more times", n)
	}
	if ps, _ := f.ListPanes(ctx); len(ps) != 0 {
		t.Fatalf("opened a terminal instead: %+v", ps)
	}
}

// A stopping daemon that still reconciles leaves its agents alone.
func TestReconcileWhileStopping(t *testing.T) {
	r, _, _, st := newACPRegistry(t)
	a := liveACP(t, r).Agents[0]
	r.CloseACP()
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetAgent(ctx, a.ID); got.EndedAt != 0 {
		t.Fatal("ended")
	}
}
