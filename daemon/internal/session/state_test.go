package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func newAgent(t *testing.T, r *Registry, kind string) (string, func() store.Agent) {
	t.Helper()
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: kind})
	if err != nil {
		t.Fatal(err)
	}
	return v.Agents[0].ID, func() store.Agent {
		v, err := r.Get(ctx, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v.Agents[0]
	}
}

// replay feeds a recorded session through the real adapters and returns the
// states the user would have seen, with "!" for attention.
func replay(t *testing.T, r *Registry, c *clock, id, kind string, get func() store.Agent) (states []string, subs [][]store.Subagent) {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "..", "docs", "samples", kind, "replay.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := c.t
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		var l struct {
			TMs     int64 `json:"t_ms"`
			Source  string
			Payload json.RawMessage
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		b, err := agent.Parse(kind, l.Source, l.Payload)
		if err != nil {
			t.Fatal(err)
		}
		c.t = start.Add(time.Duration(l.TMs) * time.Millisecond)
		if err := r.Observe(ctx, id, kind, c.t, b); err != nil {
			t.Fatal(err)
		}
		a := get()
		s := a.State
		if a.Attention {
			s += "!"
		}
		if len(states) == 0 || states[len(states)-1] != s {
			states = append(states, s)
			subs = append(subs, a.Subagents)
		}
	}
	return states, subs
}

func TestReplayClaude(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	states, _ := replay(t, r, c, id, "claude", get)
	want := []string{
		"idle",
		"working", "needs_input", "working", "idle!", // permission for a command
		"working", "needs_input", "working", "idle", "working", "idle!", // background subagent asks, reports back
		"working", "needs_input", "working", "idle!", // a question
		"working", "idle", // interrupted: the user was there, no attention
	}
	if !reflect.DeepEqual(states, want) {
		t.Fatalf("got  %v\nwant %v", states, want)
	}
	a := get()
	// Only the real subagent, not the internal helpers.
	if len(a.Subagents) != 1 || a.Subagents[0].Type != "Explore" || a.Subagents[0].Description != "count lines" ||
		a.Subagents[0].State != StateEnded || a.Subagents[0].EndedAt == 0 {
		t.Fatalf("%+v", a.Subagents)
	}
	if a.Conversation == "" || a.Transcript == "" {
		t.Fatalf("not linked: %+v", a)
	}
}

func TestReplayAgy(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "agy")
	states, _ := replay(t, r, c, id, "agy", get)
	want := []string{
		"starting", "idle", // signing in on every start isn't shown
		"working", "needs_input", "working", "idle!",
		"working", "needs_input", "working", "idle!", // subagent asks and finishes
	}
	if !reflect.DeepEqual(states, want) {
		t.Fatalf("got  %v\nwant %v", states, want)
	}
	a := get()
	if len(a.Subagents) != 1 || a.Subagents[0].Type != "research" || a.Subagents[0].State != StateEnded {
		t.Fatalf("%+v", a.Subagents)
	}
	if a.Conversation == "" || filepath.Base(a.Transcript) != "transcript_full.jsonl" {
		// The path comes from the hook, not the statusline's wrong one.
		if filepath.Separator == '\\' {
			t.Fatalf("not linked: %+v", a)
		}
	}
}

func obs(t *testing.T, r *Registry, c *clock, id, conv string, sw bool, es ...agent.Event) {
	t.Helper()
	c.t = c.t.Add(time.Second)
	if err := r.Observe(ctx, id, "claude", c.t, agent.Batch{Conversation: conv, Switch: sw, Events: es}); err != nil {
		t.Fatal(err)
	}
}

func TestObserveIgnoresOthers(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "main", false, agent.Event{Type: agent.Prompted})
	// A claude started from this agent's own shell inherits TOFU_AGENT_ID.
	obs(t, r, c, id, "nested", false, agent.Event{Type: agent.Registered})
	obs(t, r, c, id, "nested", false, agent.Event{Type: agent.TurnDone})
	if a := get(); a.State != StateWorking || a.Conversation != "main" {
		t.Fatalf("%+v", a)
	}
	// Another kind of agent, or an unknown one.
	if err := r.Observe(ctx, id, "agy", c.t, agent.Batch{Events: []agent.Event{{Type: agent.TurnDone}}}); err != nil || get().State != StateWorking {
		t.Fatal(err, get().State)
	}
	if err := r.Observe(ctx, "NOPE", "claude", c.t, agent.Batch{}); !errors.Is(err, errs.NotFound) {
		t.Fatal(err)
	}
	// /clear moves to a new conversation, which starts idle.
	obs(t, r, c, id, "main", false, agent.Event{Type: agent.SubStarted, Sub: agent.Subagent{ID: "s1"}})
	obs(t, r, c, id, "main", false, agent.Event{Type: agent.Closed})
	obs(t, r, c, id, "second", true, agent.Event{Type: agent.Registered})
	if a := get(); a.State != StateIdle || a.Conversation != "second" || a.Subagents[0].State != StateEnded {
		t.Fatalf("%+v", a)
	}
}

func TestObserveOutOfOrder(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone})
	old := agent.Batch{Conversation: "x", Events: []agent.Event{{Type: agent.Prompted}}}
	if err := r.Observe(ctx, id, "claude", c.t.Add(-500*time.Millisecond), old); err != nil {
		t.Fatal(err)
	}
	if s := get().State; s != StateIdle {
		t.Fatal(s)
	}
	// A statusline never outdates a hook.
	r.Observe(ctx, id, "claude", c.t.Add(5*time.Second), agent.Batch{Conversation: "x", Events: []agent.Event{{Type: agent.Activity, Marker: 1}}})
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted})
	if s := get().State; s != StateWorking {
		t.Fatal(s)
	}
}

func TestParallelToolsKeepWaiting(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted})
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Waiting, Key: "Bash"})
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Resolved, Key: "Read"})
	if s := get().State; s != StateNeedsInput {
		t.Fatal(s)
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Resolved, Key: "Bash"})
	if s := get().State; s != StateWorking {
		t.Fatal(s)
	}
}

// After a daemon restart, states continue from what was stored.
func TestObserveAfterRestart(t *testing.T) {
	r, f, st, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted},
		agent.Event{Type: agent.SubStarted, Sub: agent.Subagent{ID: "s1", Type: "Explore"}}, agent.Event{Type: agent.Waiting, Key: "Bash"})
	r = New(Deps{Store: st, Mux: f, Commands: r.d.Commands, Now: c.now})
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Resolved, Key: "Bash"})
	if s := get().State; s != StateWorking {
		t.Fatal(s)
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone, Subs: []agent.Subagent{{ID: "s1"}}})
	if s := get().State; s != StateWorking {
		t.Fatalf("a subagent is still running: %s", s)
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone})
	if a := get(); a.State != StateIdle || !a.Attention || a.Subagents[0].State != StateEnded {
		t.Fatalf("%+v", a)
	}
	v, _ := r.List(ctx, "", false)
	if v, err := r.Seen(ctx, v[0].ID); err != nil || v.Agents[0].Attention {
		t.Fatal(err, v)
	}
}

func TestAgyStuckSigningIn(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "agy")
	auth := agent.Batch{Switch: true, Events: []agent.Event{{Type: agent.Snapshot, State: agent.StateAuth}}}
	r.Observe(ctx, id, "agy", c.t, auth)
	r.Reconcile(ctx)
	if s := get().State; s != StateStarting {
		t.Fatal(s)
	}
	c.t = c.t.Add(authGrace + time.Second)
	r.Reconcile(ctx)
	if s := get().State; s != StateAuthRequired {
		t.Fatal(s)
	}
}

func TestSubscribe(t *testing.T) {
	r, f, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	snap, ch, cancel, err := r.Subscribe(ctx)
	if err != nil || snap.Type != EventSnapshot || len(snap.Sessions) != 1 {
		t.Fatal(err, snap)
	}
	next := func() Event {
		t.Helper()
		select {
		case e := <-ch:
			return e
		default:
			t.Fatal("no event")
			return Event{}
		}
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted})
	if e := next(); e.Type != EventUpdated || e.Session.State != StateWorking {
		t.Fatalf("%+v", e)
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Activity, Marker: 5})
	if len(ch) != 0 {
		t.Fatal("an unchanged agent must not publish")
	}
	f.KillSession(ctx, get().MuxSession)
	r.Reconcile(ctx)
	if e := next(); e.Type != EventEnded || e.Session.Agents[0].State != StateEnded {
		t.Fatalf("%+v", e)
	}
	if err := r.Delete(ctx, snap.Sessions[0].ID); err != nil {
		t.Fatal(err)
	}
	if e := next(); e.Type != EventDeleted || e.ID != snap.Sessions[0].ID {
		t.Fatalf("%+v", e)
	}
	// A subscriber that doesn't read is dropped, and cancelling twice is fine.
	for i := 0; i <= hubBuffer; i++ {
		r.hub.send(Event{Type: EventUpdated})
	}
	cancel()
	cancel()
}

// Claude can end its turn with a command running: it isn't resting.
func TestBackgroundCommands(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted})
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone, Background: []string{"npm test"}})
	if a := get(); a.State != StateIdle || !slices.Equal(a.Background, []string{"npm test"}) {
		t.Fatalf("%+v", a)
	}
	_, ch, cancel, err := r.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone})
	if a := get(); a.Background != nil || len(ch) != 1 {
		t.Fatalf("%+v, %d events", a, len(ch))
	}
	// A new conversation has nothing running.
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone, Background: []string{"npm test"}})
	obs(t, r, c, id, "y", true, agent.Event{Type: agent.Registered})
	if a := get(); a.Background != nil {
		t.Fatalf("%+v", a)
	}
}

// A Stop hook can make Claude go on after its turn ended.
func TestWorkingAgainWithoutAPrompt(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted})
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.TurnDone})
	// A report from before the end changes nothing.
	r.Observe(ctx, id, "claude", c.t.Add(-500*time.Millisecond), agent.Batch{Conversation: "x", Events: []agent.Event{{Type: agent.Busy}}})
	if a := get(); a.State != StateIdle || !a.Attention {
		t.Fatalf("%+v", a)
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Busy})
	if a := get(); a.State != StateWorking || a.Attention {
		t.Fatalf("%+v", a)
	}
}

// Once the user answered, nothing asks for them again: not the tool that is
// still running, nor Claude's late notice about the same question.
func TestAnsweredStopsAsking(t *testing.T) {
	r, _, _, c := setup(t)
	id, get := newAgent(t, r, "claude")
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Prompted},
		agent.Event{Type: agent.SubStarted, Sub: agent.Subagent{ID: "s1"}}, agent.Event{Type: agent.Waiting, Owner: "s1", Key: "Bash"})
	r.answered(ctx, id)
	if s := get().State; s != StateWorking {
		t.Fatal(s)
	}
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Waiting})
	if s := get().State; s != StateWorking {
		t.Fatalf("late notice: %s", s)
	}
	// A real new question counts at once, and a notice alone later on.
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Waiting, Key: "Edit"})
	if s := get().State; s != StateNeedsInput {
		t.Fatal(s)
	}
	r.answered(ctx, id)
	c.t = c.t.Add(lateNotice)
	obs(t, r, c, id, "x", false, agent.Event{Type: agent.Waiting})
	if s := get().State; s != StateNeedsInput {
		t.Fatal(s)
	}
}
