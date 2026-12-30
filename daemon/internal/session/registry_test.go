package session

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

var ctx = context.Background()

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func setup(t *testing.T) (*Registry, *mux.Fake, *store.Store, *clock) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.UpsertProject(ctx, store.Project{ID: "proj", Root: `C:\code\proj`, Source: store.SourceAPI})
	f := mux.NewFake()
	c := &clock{t: time.Unix(1797140000, 0)}
	r := New(Deps{
		Store: st, Mux: f, Device: "pc", APIURL: "http://127.0.0.1:47800",
		Commands: map[string]string{"claude": "claude", "agy": "agy", "shell": ""}, Now: c.now,
	})
	return r, f, st, c
}

func TestULID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
	at := time.UnixMilli(1797140406000)
	a, b := NewULID(at), NewULID(at)
	if !re.MatchString(a) || a == b || a[:10] != b[:10] {
		t.Fatalf("%s %s", a, b)
	}
	if NewULID(at.Add(time.Millisecond))[:10] <= a[:10] {
		t.Fatal("not time-sortable")
	}
	if Short("01JF00000000000000000ABCDE") != "0abcde" {
		t.Fatal(Short("01JF00000000000000000ABCDE"))
	}
}

// A mixed session: Claude on the backend, agy on the frontend.
func TestMixedSession(t *testing.T) {
	r, f, _, _ := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Title: "auth rework", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	agy, err := r.AddAgent(ctx, v.ID, AddOpts{Kind: "agy"})
	if err != nil {
		t.Fatal(err)
	}
	v, _ = r.Get(ctx, v.ID)
	if len(v.Agents) != 2 || v.Agents[0].Kind != "claude" || v.Agents[1].Kind != "agy" || v.State != StateStarting || v.Title != "auth rework" {
		t.Fatalf("%+v", v)
	}
	for _, a := range v.Agents {
		p, ok := f.Get(a.MuxSession)
		if !ok {
			t.Fatalf("no mux session for %s", a.Kind)
		}
		o, cmd := p.Opts, a.Kind
		if a.Kind == "claude" {
			cmd += claudeAllowed("")
		}
		if a.MuxSession != "tofu-proj-"+Short(a.ID) || o.Window != a.Kind+"-"+Short(a.ID) || o.Command != cmd ||
			o.Cwd != `C:\code\proj` || o.Env["TOFU_SESSION_ID"] != v.ID || o.Env["TOFU_AGENT_ID"] != a.ID ||
			o.Env["TOFU_PROJECT"] != "proj" || o.Env["TOFU_DEVICE"] != "pc" || o.Env["TOFU_API"] != "http://127.0.0.1:47800" {
			t.Fatalf("%s: agent %+v opts %+v", a.Kind, a, o)
		}
	}
	// Resolve by short ids.
	if got, err := r.Get(ctx, Short(v.ID)); err != nil || got.ID != v.ID {
		t.Fatalf("session by short id: %v", err)
	}
	if got, err := r.Agent(ctx, v.ID, Short(agy.ID)); err != nil || got.ID != agy.ID {
		t.Fatalf("agent by short id: %v", err)
	}
	// An agent of another session isn't reachable through this one.
	other, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	if _, err := r.Agent(ctx, v.ID, other.Agents[0].ID); !errors.Is(err, errs.NotFound) {
		t.Fatalf("cross-session agent: %v", err)
	}
}

func TestCreateValidation(t *testing.T) {
	r, _, _, _ := setup(t)
	if _, err := r.Create(ctx, CreateOpts{Project: "nope", Agent: "claude"}); !errors.Is(err, errs.BadRequest) {
		t.Fatal(err)
	}
	if _, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "vim"}); !errors.Is(err, errs.BadRequest) {
		t.Fatal(err)
	}
	if list, _ := r.List(ctx, "", true); len(list) != 0 {
		t.Fatal("rejected create left a session behind")
	}
	v, err := r.Create(ctx, CreateOpts{Project: "proj"})
	if err != nil || v.State != StateEmpty || len(v.Agents) != 0 {
		t.Fatalf("empty session: %+v %v", v, err)
	}
	if _, err := r.AddAgent(ctx, v.ID, AddOpts{Kind: "vim"}); !errors.Is(err, errs.BadRequest) {
		t.Fatal(err)
	}
}

// Nothing ran, so nothing is kept.
func TestAgentStartFailure(t *testing.T) {
	r, f, _, _ := setup(t)
	f.Fail = errors.New("boom")
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	if err == nil || v.ID != "" {
		t.Fatalf("%+v %v", v, err)
	}
	if list, _ := r.List(ctx, "", true); len(list) != 0 {
		t.Fatalf("kept: %+v", list)
	}
}

func TestLifecycleEndReopenDelete(t *testing.T) {
	r, f, _, c := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	r.AddAgent(ctx, v.ID, AddOpts{Kind: "agy"})
	converse(t, r, v.Agents[0].ID)

	if err := r.Delete(ctx, v.ID); !errors.Is(err, errs.Conflict) {
		t.Fatal("deleting a live session must be refused")
	}
	// Killing one agent keeps the session live.
	if _, err := r.KillAgent(ctx, v.ID, v.Agents[0].ID); err != nil {
		t.Fatal(err)
	}
	if g, _ := r.Get(ctx, v.ID); g.EndedAt != 0 || g.Agents[0].State != StateEnded {
		t.Fatalf("after one kill: %+v", g)
	}
	c.t = c.t.Add(time.Minute)
	e, err := r.End(ctx, v.ID)
	if err != nil || e.State != StateEnded || e.EndedAt != c.t.Unix() {
		t.Fatalf("end: %+v %v", e, err)
	}
	for _, a := range e.Agents {
		if _, ok := f.Get(a.MuxSession); ok || a.EndedAt == 0 {
			t.Fatalf("agent still running after end: %+v", a)
		}
	}
	if err := r.Input(ctx, v.ID, e.Agents[1].ID, "x", false); !errors.Is(err, errs.Conflict) {
		t.Fatal("input to an ended agent must be refused")
	}
	// Adding an agent reopens it.
	if _, err := r.AddAgent(ctx, v.ID, AddOpts{Kind: "claude"}); err != nil {
		t.Fatal(err)
	}
	if g, _ := r.Get(ctx, v.ID); g.EndedAt != 0 || len(g.Agents) != 3 {
		t.Fatalf("reopen: %+v", g)
	}
	r.End(ctx, v.ID)
	if err := r.Delete(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ctx, v.ID); !errors.Is(err, errs.NotFound) {
		t.Fatal("deleted session still there")
	}
}

func TestEndEmptySession(t *testing.T) {
	r, _, _, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj"})
	if e, err := r.End(ctx, v.ID); err != nil || e.State != StateEnded {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := r.Get(ctx, v.ID); !errors.Is(err, errs.NotFound) {
		t.Fatal("a session that never had agents is not kept")
	}
}

func TestInputKeysScreen(t *testing.T) {
	r, f, _, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	a := v.Agents[0]
	if err := r.Input(ctx, v.ID, a.ID, "hello; $x", true); err != nil {
		t.Fatal(err)
	}
	if err := r.Keys(ctx, v.ID, a.ID, []string{"Escape", "C-c"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"C-x"}, {"Escape", "rm -rf /"}, {}} {
		if err := r.Keys(ctx, v.ID, a.ID, bad); !errors.Is(err, errs.BadRequest) {
			t.Errorf("keys %v should be refused: %v", bad, err)
		}
	}
	p, _ := f.Get(a.MuxSession)
	want := []string{"text:hello; $x", "key:Enter", "key:Escape", "key:C-c"}
	if len(p.Input) != len(want) {
		t.Fatalf("%v", p.Input)
	}
	for i := range want {
		if p.Input[i] != want[i] {
			t.Fatalf("%v", p.Input)
		}
	}
	if s, err := r.Screen(ctx, v.ID, a.ID, 10); err != nil || s == "" {
		t.Fatal(err)
	}
	if _, argv, err := r.AttachCommand(ctx, v.ID, Short(a.ID)); err != nil || argv[1] != a.MuxSession {
		t.Fatalf("%v %v", argv, err)
	}
}

func TestSummaryState(t *testing.T) {
	x := store.Session{}
	ag := func(states ...string) []store.Agent {
		var out []store.Agent
		for _, s := range states {
			out = append(out, store.Agent{State: s})
		}
		return out
	}
	cases := []struct {
		agents []store.Agent
		want   string
	}{
		{nil, StateEmpty},
		{ag(StateIdle, StateWorking), StateWorking},
		{ag(StateWorking, StateNeedsInput, StateError), StateNeedsInput},
		{ag("some_future_state"), StateStarting},
		{[]store.Agent{{State: StateEnded, EndedAt: 1}, {State: StateIdle}}, StateIdle},
	}
	for _, c := range cases {
		if got := summaryState(x, c.agents); got != c.want {
			t.Errorf("%v: got %s want %s", c.agents, got, c.want)
		}
	}
	if summaryState(store.Session{EndedAt: 1}, ag(StateIdle)) != StateEnded {
		t.Error("ended session")
	}
}

func TestReconcileEndsVanishedAgentsAndSessions(t *testing.T) {
	r, f, _, c := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	r.AddAgent(ctx, v.ID, AddOpts{Kind: "agy"})
	v, _ = r.Get(ctx, v.ID)

	f.Remove(v.Agents[0].MuxSession) // claude exited
	r.Reconcile(ctx)
	g, _ := r.Get(ctx, v.ID)
	if g.Agents[0].State != StateEnded || g.Agents[1].State != StateStarting || g.EndedAt != 0 {
		t.Fatalf("one gone: %+v", g)
	}
	p, _ := f.Get(v.Agents[1].MuxSession)
	p.Pane.Dead = true
	f.Add(p.Pane) // agy's pane is dead
	r.Reconcile(ctx)
	if g, _ := r.Get(ctx, v.ID); g.EndedAt == 0 || g.State != StateEnded {
		t.Fatalf("all gone: %+v", g)
	}
	// Nothing happened in it: it goes once the grace is over.
	c.t = c.t.Add(emptyGrace)
	r.Reconcile(ctx)
	if _, err := r.Get(ctx, v.ID); !errors.Is(err, errs.NotFound) {
		t.Fatalf("empty session kept: %v", err)
	}
}

// Daemon restart: the store keeps agents, the multiplexer keeps panes, and
// pane IDs may have changed.
func TestReconcileAfterRestartRelinks(t *testing.T) {
	r, f, st, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	f.Renumber()
	r2 := New(Deps{Store: st, Mux: f, Commands: map[string]string{"claude": "claude"}})
	if err := r2.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	g, _ := r2.Get(ctx, v.ID)
	p, _ := f.Get(g.Agents[0].MuxSession)
	if g.Agents[0].MuxPane != p.PaneID || g.EndedAt != 0 {
		t.Fatalf("not re-linked: %+v vs %s", g, p.PaneID)
	}
}

func TestReconcileRevivesAgentAndSession(t *testing.T) {
	r, f, _, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	p, _ := f.Get(v.Agents[0].MuxSession)
	f.Remove(p.SessionName)
	r.Reconcile(ctx)
	if g, _ := r.Get(ctx, v.ID); g.EndedAt == 0 {
		t.Fatal("should have ended")
	}
	f.Add(p.Pane)
	r.Reconcile(ctx)
	if g, _ := r.Get(ctx, v.ID); g.EndedAt != 0 || g.Agents[0].EndedAt != 0 {
		t.Fatalf("not revived: %+v", g)
	}
}

func TestReconcileUntrackedAndMuxErrors(t *testing.T) {
	r, f, _, _ := setup(t)
	r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	f.Add(mux.Pane{SessionName: "mine", WindowName: "bash", PaneID: "%1", CurrentCommand: "bash"})
	r.Reconcile(ctx)
	if u := r.Untracked(); len(u) != 1 || u[0].MuxSession != "mine" {
		t.Fatalf("%+v", u)
	}
	f.Fail = errors.New("psmux crashed")
	if err := r.Reconcile(ctx); err == nil {
		t.Fatal("want error")
	}
	f.Fail = nil
	if live, _ := r.List(ctx, "", false); len(live) != 1 || live[0].State == StateEnded {
		t.Fatalf("ended on mux error: %+v", live)
	}
}

func TestPrune(t *testing.T) {
	r, _, _, c := setup(t)
	old, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	converse(t, r, old.Agents[0].ID)
	r.End(ctx, old.ID)
	c.t = c.t.Add(20 * 24 * time.Hour)
	recent, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	converse(t, r, recent.Agents[0].ID)
	r.End(ctx, recent.ID)
	live, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	c.t = c.t.Add(11 * 24 * time.Hour) // old ended 31 days ago, recent 11

	if n, _ := r.Prune(ctx, 0); n != 0 {
		t.Fatal("retention 0 must keep everything")
	}
	if n, err := r.Prune(ctx, 30); err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if _, err := r.Get(ctx, old.ID); !errors.Is(err, errs.NotFound) {
		t.Fatal("old session should be pruned")
	}
	for _, id := range []string{recent.ID, live.ID} {
		if _, err := r.Get(ctx, id); err != nil {
			t.Fatalf("%s should stay: %v", id, err)
		}
	}
}
