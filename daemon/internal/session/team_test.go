package session

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func team(auto bool) *store.Team {
	return &store.Team{ClaudeAuto: auto, Members: []store.Member{
		{Role: "orchestrator", Kind: "claude", Model: "opus", Effort: "high"},
		{Role: "frontend", Kind: "agy", Model: "gemini-4-neon-high", Mode: "accept-edits", Max: 2, Note: "UI work"},
		{Role: "reviewer", Kind: "claude", Model: "opus", Effort: "max"},
	}}
}

// keyOf is the key Tofu gave an agent when starting it.
func keyOf(t *testing.T, f *mux.Fake, a store.Agent) string {
	t.Helper()
	p, ok := f.Get(a.MuxSession)
	if !ok {
		t.Fatalf("no pane for %s", a.ID)
	}
	return p.Opts.Env["TOFU_TEAM_KEY"]
}

func observe(t *testing.T, r *Registry, c *clock, id string, types ...agent.Type) {
	t.Helper()
	for _, typ := range types {
		c.t = c.t.Add(time.Second)
		b := agent.Batch{Conversation: "conv-" + id, Switch: true, Events: []agent.Event{{Type: typ}}}
		a, _ := r.d.Store.GetAgent(ctx, id)
		if a.Transcript != "" {
			b.Conversation, b.Transcript = a.Conversation, a.Transcript
		}
		if err := r.Observe(ctx, id, a.Kind, c.t, b); err != nil {
			t.Fatal(err)
		}
	}
}

// typed waits for a text to reach an agent's terminal (tasks go in from a
// goroutine).
func typed(t *testing.T, f *mux.Fake, a store.Agent, text string) {
	t.Helper()
	for range 200 {
		if p, _ := f.Get(a.MuxSession); strings.Contains(strings.Join(p.Input, "\n"), text) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	p, _ := f.Get(a.MuxSession)
	t.Fatalf("%q never typed into %s: %q", text, a.ID, p.Input)
}

func agentOf(t *testing.T, r *Registry, session, id string) store.Agent {
	t.Helper()
	v, err := r.Get(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no agent %s", id)
	return store.Agent{}
}

func TestTeamStartsTheOrchestrator(t *testing.T) {
	r, f, _, _ := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: team(false), Task: "Build the settings page"})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	p, _ := f.Get(o.MuxSession)
	if o.Role != "orchestrator" || o.Model != "opus" || o.Effort != "high" || p.Opts.Command != "claude --model 'opus' --effort 'high'" {
		t.Fatalf("%+v %q", o, p.Opts.Command)
	}
	if len(keyOf(t, f, o)) != 64 || v.Team == nil || len(v.Team.Members) != 3 {
		t.Fatalf("key %q team %+v", keyOf(t, f, o), v.Team)
	}
	// Bad teams are refused before anything starts.
	for _, bad := range []*store.Team{
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}}},
		{Members: []store.Member{{Role: "lead", Kind: "claude"}, {Role: "worker", Kind: "agy"}}},
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}, {Role: "orchestrator", Kind: "agy"}}},
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}, {Role: "x", Kind: "shell"}}},
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude", Model: "opus'; rm -rf /"}, {Role: "x", Kind: "agy"}}},
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude", Mode: "auto"}, {Role: "x", Kind: "agy"}}},
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}, {Role: "x", Kind: "agy", Max: 9}}},
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude"}, {Role: "Bad Role", Kind: "agy"}}},
	} {
		if _, err := r.Create(ctx, CreateOpts{Project: "proj", Team: bad}); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%+v: %v", bad.Members, err)
		}
	}
}

func TestModelAndEffort(t *testing.T) {
	r, f, _, _ := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "agy", Model: "gemini-4-neon-high", Effort: "low", Mode: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	// The model id fixes the effort: no --effort that says otherwise.
	p, _ := f.Get(v.Agents[0].MuxSession)
	if p.Opts.Command != "agy --model 'gemini-4-neon-high' --mode 'auto'" || p.Opts.Env["TOFU_TEAM_KEY"] != "" || v.Agents[0].Effort != "" {
		t.Fatalf("%q %v %q", p.Opts.Command, p.Opts.Env, v.Agents[0].Effort)
	}
	// A model that fixes none takes it.
	v2, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "agy", Model: "gemini-pro-orchestrator-neon", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := f.Get(v2.Agents[0].MuxSession); p.Opts.Command != "agy --model 'gemini-pro-orchestrator-neon' --effort 'high'" {
		t.Fatalf("%q", p.Opts.Command)
	}
	for _, o := range []CreateOpts{
		{Project: "proj", Agent: "claude", Effort: "none"},
		{Project: "proj", Agent: "claude", Mode: "auto"},
		{Project: "proj", Agent: "shell", Model: "opus"},
		{Project: "proj", Agent: "claude", Model: "$(whoami)"},
		{Project: "proj", Task: "no agent"},
	} {
		if _, err := r.Create(ctx, o); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%+v: %v", o, err)
		}
	}
	// What the agent reports running with shows on it.
	id := v.Agents[0].ID
	r.Observe(ctx, id, "agy", r.d.Now(), agent.Batch{Model: "Gemini 4 Neon (High)", Effort: "low", Events: []agent.Event{{Type: agent.Registered}}})
	if a := agentOf(t, r, v.ID, id); a.Running == nil || a.Running.Model != "Gemini 4 Neon (High)" || a.Running.Effort != "low" {
		t.Fatalf("%+v", a.Running)
	}
}

func TestTeamHandoffs(t *testing.T) {
	r, f, _, c := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: team(false)})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)

	// Only the agent with its own key gets in.
	if _, err := r.Ask(ctx, o.ID, "nope", "frontend", "x"); !errors.Is(err, errs.Forbidden) {
		t.Fatal(err)
	}
	if _, err := r.Ask(ctx, o.ID, key, "designer", "x"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("unknown role: %v", err)
	}
	if _, err := r.Ask(ctx, o.ID, key, "orchestrator", "x"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("itself: %v", err)
	}

	// A role with no agent yet: Tofu starts one with the task.
	h, err := r.Ask(ctx, o.ID, key, "frontend", "Make the header blue")
	if err != nil || h.State != HandStarting || h.To == "" || h.Kind != "agy" {
		t.Fatalf("%+v %v", h, err)
	}
	w := agentOf(t, r, v.ID, h.To)
	p, _ := f.Get(w.MuxSession)
	if w.Role != "frontend" || p.Opts.Command != "agy --model 'gemini-4-neon-high' --mode 'accept-edits'" {
		t.Fatalf("%+v %q", w, p.Opts.Command)
	}
	// A worker can't hand out tasks.
	if _, err := r.Ask(ctx, w.ID, keyOf(t, f, w), "frontend", "x"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("worker asks: %v", err)
	}
	// Ready: the task is typed in; it works, then finishes.
	observe(t, r, c, w.ID, agent.Registered)
	typed(t, f, w, "Make the header blue")
	if got, _, _ := r.Wait(ctx, o.ID, key, h.ID, time.Second); got.State != HandSent {
		t.Fatalf("sent: %+v", got)
	}
	observe(t, r, c, w.ID, agent.Prompted)
	// While it works, the role is busy up to its max: a second one starts.
	h2, err := r.Ask(ctx, o.ID, key, "frontend", "Make the footer red")
	if err != nil || h2.To == w.ID || h2.State != HandStarting {
		t.Fatalf("%+v %v", h2, err)
	}
	if _, err := r.Ask(ctx, o.ID, key, "frontend", "A third"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("max 2: %v", err)
	}
	if _, err := r.Ask(ctx, o.ID, key, w.ID, "Also this"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("busy agent: %v", err)
	}
	c.t = c.t.Add(time.Minute)
	observe(t, r, c, w.ID, agent.TurnDone)
	got, _, err := r.Wait(ctx, o.ID, key, h.ID, time.Second)
	if err != nil || got.State != HandDone || got.DoneAt == 0 {
		t.Fatalf("%+v %v", got, err)
	}
	// Done: the agent is free for the next task, named by its short id.
	h3, err := r.Ask(ctx, o.ID, key, Short(w.ID), "Now the sidebar")
	if err != nil || h3.To != w.ID || h3.State != HandSent {
		t.Fatalf("%+v %v", h3, err)
	}

	// A Claude role waits for the user, and the view says so.
	hr, err := r.Ask(ctx, o.ID, key, "reviewer", "Review the header")
	if err != nil || hr.State != HandApproval || hr.To != "" {
		t.Fatalf("%+v %v", hr, err)
	}
	if got, _, _ := r.Wait(ctx, o.ID, key, hr.ID, time.Second); got.State != HandApproval {
		t.Fatalf("%+v", got)
	}
	vv, _ := r.Get(ctx, v.ID)
	if vv.Agents[0].Approvals != 1 || len(vv.Handoffs) != 4 {
		t.Fatalf("%+v %d", vv.Agents[0], len(vv.Handoffs))
	}
	if _, err := r.Ask(ctx, o.ID, key, "reviewer", "Again"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("an approval holds the role's place: %v", err)
	}
	// The user lets it through, edited: a reviewer starts with that text.
	ok, err := r.Approve(ctx, v.ID, hr.ID, true, "Review the header, and be strict")
	if err != nil || ok.State != HandStarting || ok.Text != "Review the header, and be strict" {
		t.Fatalf("%+v %v", ok, err)
	}
	rv := agentOf(t, r, v.ID, ok.To)
	if p, _ := f.Get(rv.MuxSession); rv.Role != "reviewer" || p.Opts.Command != "claude --model 'opus' --effort 'max'" {
		t.Fatalf("%+v %q", rv, p.Opts.Command)
	}
	if _, err := r.Approve(ctx, v.ID, hr.ID, true, ""); !errors.Is(err, errs.Conflict) {
		t.Fatalf("twice: %v", err)
	}
	// It answers; wait gives back what it said after the task.
	transcriptAt(t, r, rv.ID, `{"type":"user","message":{"role":"user","content":"Review the header"}}`+"\n"+
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Looks good, one nit."}]}}`+"\n")
	observe(t, r, c, rv.ID, agent.Prompted, agent.TurnDone)
	got, reply, err := r.Wait(ctx, o.ID, key, ok.ID, time.Second)
	if err != nil || got.State != HandDone || reply != "Looks good, one nit." {
		t.Fatalf("%+v %q %v", got, reply, err)
	}
	// A refused one never reaches an agent.
	hx, _ := r.Ask(ctx, o.ID, key, "reviewer", "Review again")
	if x, err := r.Approve(ctx, v.ID, hx.ID, false, ""); err != nil || x.State != HandRefused {
		t.Fatalf("%+v %v", x, err)
	}

	// The orchestrator can stop the others, but not itself.
	if err := r.StopMember(ctx, o.ID, key, o.ID); !errors.Is(err, errs.Forbidden) {
		t.Fatal(err)
	}
	if err := r.StopMember(ctx, o.ID, key, h2.To); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := r.Wait(ctx, o.ID, key, h2.ID, time.Second); got.State != HandEnded {
		t.Fatalf("stopped: %+v", got)
	}
	tv, err := r.Team(ctx, o.ID, key)
	if err != nil || tv.Me != "orchestrator" || len(tv.Agents) != 3 {
		t.Fatalf("%+v %v", tv, err)
	}
}

func TestTeamAutoReachesClaude(t *testing.T) {
	r, f, _, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Team: team(true)})
	o := v.Agents[0]
	h, err := r.Ask(ctx, o.ID, keyOf(t, f, o), "reviewer", "Review it")
	if err != nil || h.State != HandStarting {
		t.Fatalf("%+v %v", h, err)
	}
	// Without a team, nobody gets in, even with a key from elsewhere.
	_, err = r.Team(ctx, newAgentID(t, r), "x")
	if !errors.Is(err, errs.Forbidden) {
		t.Fatal(err)
	}
}

func newAgentID(t *testing.T, r *Registry) string {
	id, _ := newAgent(t, r, "claude")
	return id
}

// While the orchestrator blocks in `tofu team wait`, its view says whom it
// waits for; its state doesn't change, and the flag goes when wait returns.
func TestTeamWaitShowsWaiting(t *testing.T) {
	r, f, _, c := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Team: team(true)})
	o := v.Agents[0]
	key := keyOf(t, f, o)
	h, err := r.Ask(ctx, o.ID, key, "frontend", "Make the header blue")
	if err != nil {
		t.Fatal(err)
	}
	w := agentOf(t, r, v.ID, h.To)
	observe(t, r, c, w.ID, agent.Registered, agent.Prompted)
	observe(t, r, c, o.ID, agent.Registered, agent.Prompted)

	done := make(chan Handoff)
	go func() {
		got, _, _ := r.Wait(ctx, o.ID, key, h.ID, 30*time.Second)
		done <- got
	}()
	waiting := func() []string { return agentOf(t, r, v.ID, o.ID).Waiting }
	for i := 0; len(waiting()) == 0; i++ {
		if i > 200 {
			t.Fatal("never shown waiting")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := agentOf(t, r, v.ID, o.ID); got.State != StateWorking || strings.Join(got.Waiting, ",") != "frontend" {
		t.Fatalf("%s %v", got.State, got.Waiting)
	}
	if len(agentOf(t, r, v.ID, w.ID).Waiting) != 0 {
		t.Fatal("the worker waits for nobody")
	}
	c.t = c.t.Add(time.Minute)
	observe(t, r, c, w.ID, agent.TurnDone)
	if got := <-done; got.State != HandDone {
		t.Fatalf("%+v", got)
	}
	if len(waiting()) != 0 {
		t.Fatalf("still waiting: %v", waiting())
	}
}
