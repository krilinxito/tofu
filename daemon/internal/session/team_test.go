package session

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/project"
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
	if o.Role != "orchestrator" || o.Model != "opus" || o.Effort != "high" || p.Opts.Command != "claude --model 'opus' --effort 'high'"+claudeAllowed("") {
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
		{Members: []store.Member{{Role: "orchestrator", Kind: "claude", Mode: "bogus"}, {Role: "x", Kind: "agy"}}},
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
	if p.Opts.Command != "agy --model 'gemini-4-neon-high' --mode 'auto'" || len(p.Opts.Env["TOFU_TEAM_KEY"]) != 64 || v.Agents[0].Effort != "" {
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
	// Claude supports official --permission-mode values (ADR 0031).
	v3, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude", Model: "sonnet", Effort: "medium", Mode: "accept-edits"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := f.Get(v3.Agents[0].MuxSession); p.Opts.Command != "claude --model 'sonnet' --effort 'medium'"+claudeAllowed("")+" --permission-mode 'acceptEdits'" {
		t.Fatalf("%q", p.Opts.Command)
	}
	v4, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := f.Get(v4.Agents[0].MuxSession); p.Opts.Command != "claude --dangerously-skip-permissions" {
		t.Fatalf("%q", p.Opts.Command)
	}
	v5, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "agy", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := f.Get(v5.Agents[0].MuxSession); p.Opts.Command != "agy --dangerously-skip-permissions" {
		t.Fatalf("%q", p.Opts.Command)
	}
	for _, o := range []CreateOpts{
		{Project: "proj", Agent: "claude", Effort: "none"},
		{Project: "proj", Agent: "claude", Mode: "bogus"},
		{Project: "proj", Agent: "agy", Mode: "bogus"},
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
	// The agent repeats its call: still one question for the user.
	if again, err := r.Ask(ctx, o.ID, key, "reviewer", "Review the header"); err != nil || again.ID != hr.ID {
		t.Fatalf("%+v %v", again, err)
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
	if p, _ := f.Get(rv.MuxSession); rv.Role != "reviewer" || p.Opts.Command != "claude --model 'opus' --effort 'max'"+claudeAllowed("") {
		t.Fatalf("%+v %q", rv, p.Opts.Command)
	}
	// Letting it through again, from another screen, is no error and starts
	// nothing; another answer comes too late.
	if x, err := r.Approve(ctx, v.ID, hr.ID, true, ""); err != nil || x.To != ok.To {
		t.Fatalf("twice: %+v %v", x, err)
	}
	if vv, _ := r.Get(ctx, v.ID); len(vv.Agents) != 4 {
		t.Fatalf("%d agents", len(vv.Agents))
	}
	if _, err := r.Approve(ctx, v.ID, hr.ID, false, ""); !errors.Is(err, errs.Conflict) {
		t.Fatalf("refused after letting it through: %v", err)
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

func TestTeamWaitManyAndFiles(t *testing.T) {
	r, f, _, c := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: team(true)})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)
	h1, err := r.Ask(ctx, o.ID, key, "frontend", "Edit button")
	if err != nil {
		t.Fatal(err)
	}
	h2, err := r.Ask(ctx, o.ID, key, "frontend", "Edit footer")
	if err != nil {
		t.Fatal(err)
	}
	w1, w2 := agentOf(t, r, v.ID, h1.To), agentOf(t, r, v.ID, h2.To)
	transcriptAt(t, r, w1.ID,
		`{"type":"USER_INPUT","content":"Edit button"}`+"\n"+
			`{"type":"PLANNER_RESPONSE","content":"Updated button.","tool_calls":[{"name":"edit_file","args":{"Path":"src/Button.svelte","Target":"a","Replacement":"b"}},{"name":"write_file","args":{"Path":"src/Button.test.ts","Content":"ok"}}]}`+"\n")
	transcriptAt(t, r, w2.ID,
		`{"type":"USER_INPUT","content":"Edit footer"}`+"\n"+
			`{"type":"PLANNER_RESPONSE","content":"Updated footer.","tool_calls":[{"name":"edit_file","args":{"Path":"src/Footer.svelte","Target":"x","Replacement":"y"}}]}`+"\n")
	observe(t, r, c, w1.ID, agent.Prompted)
	observe(t, r, c, w2.ID, agent.Prompted)
	observe(t, r, c, o.ID, agent.Registered, agent.Prompted)

	// --any wakes as soon as h2 finishes, while h1 is still working.
	anyCh := make(chan []WaitResult, 1)
	go func() {
		res, err := r.WaitMany(ctx, o.ID, key, []string{h1.ID, h2.ID}, true, 30*time.Second)
		if err != nil {
			t.Errorf("WaitMany any: %v", err)
		}
		anyCh <- res
	}()
	time.Sleep(50 * time.Millisecond)
	c.t = c.t.Add(20 * time.Second)
	observe(t, r, c, w2.ID, agent.TurnDone)
	resAny := <-anyCh
	if len(resAny) != 2 || resAny[0].Handoff.State != HandWorking || resAny[1].Handoff.State != HandDone {
		t.Fatalf("any result: %+v", resAny)
	}
	if !slices.Equal(resAny[1].Handoff.Files, []string{"src/Footer.svelte"}) || resAny[1].Reply != "Updated footer." {
		t.Fatalf("h2 outcome: files=%v reply=%q", resAny[1].Handoff.Files, resAny[1].Reply)
	}

	// Wait-all waits until h1 also finishes, then returns both done with files.
	allCh := make(chan []WaitResult, 1)
	go func() {
		res, err := r.WaitMany(ctx, o.ID, key, []string{h1.ID, h2.ID}, false, 30*time.Second)
		if err != nil {
			t.Errorf("WaitMany all: %v", err)
		}
		allCh <- res
	}()
	time.Sleep(50 * time.Millisecond)
	c.t = c.t.Add(30 * time.Second)
	observe(t, r, c, w1.ID, agent.TurnDone)
	resAll := <-allCh
	if len(resAll) != 2 || resAll[0].Handoff.State != HandDone || resAll[1].Handoff.State != HandDone {
		t.Fatalf("all result: %+v", resAll)
	}
	if !slices.Equal(resAll[0].Handoff.Files, []string{"src/Button.svelte", "src/Button.test.ts"}) {
		t.Fatalf("h1 files = %v", resAll[0].Handoff.Files)
	}

	// `tofu team` (read-only even from a worker) exposes files touched on handoffs.
	tv, err := r.Team(ctx, w1.ID, keyOf(t, f, w1))
	if err != nil {
		t.Fatal(err)
	}
	if len(tv.Handoffs) != 2 || !slices.Equal(tv.Handoffs[0].Files, []string{"src/Button.svelte", "src/Button.test.ts"}) {
		t.Fatalf("team handoffs: %+v", tv.Handoffs)
	}
}

func TestTeamClearAndFresh(t *testing.T) {
	origGrace := clearGrace
	clearGrace = 100 * time.Millisecond
	t.Cleanup(func() { clearGrace = origGrace })

	r, f, _, c := setup(t)
	tm := &store.Team{ClaudeAuto: true, Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "worker", Kind: "agy", Brief: "Role brief.", Max: 1},
	}}
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: tm})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)
	h1, err := r.Ask(ctx, o.ID, key, "worker", "Task one")
	if err != nil {
		t.Fatal(err)
	}
	w := agentOf(t, r, v.ID, h1.To)
	observe(t, r, c, w.ID, agent.Registered)
	typed(t, f, w, "Task one")
	observe(t, r, c, w.ID, agent.Prompted)

	// Cannot clear while busy.
	if err := r.ClearMember(ctx, o.ID, key, w.ID); !errors.Is(err, errs.Conflict) {
		t.Fatalf("clear while busy: %v", err)
	}
	// Worker cannot clear orchestrator or itself.
	if err := r.ClearMember(ctx, w.ID, keyOf(t, f, w), o.ID); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("worker clear lead: %v", err)
	}
	observe(t, r, c, w.ID, agent.TurnDone)
	if err := r.ClearMember(ctx, o.ID, key, Short(w.ID)); err != nil {
		t.Fatalf("clear idle: %v", err)
	}
	typed(t, f, w, "text:/clear")

	// --fresh sends /clear and waits for conversation switch before typing role brief + new task.
	h2, err := r.AskWithOpts(ctx, o.ID, key, AskOpts{To: "worker", Text: "Task two", Fresh: true})
	if err != nil || !h2.Fresh || h2.To != w.ID || h2.State != HandStarting {
		t.Fatalf("fresh ask: %+v %v", h2, err)
	}
	// Simulate /clear switching to a new conversation.
	c.t = c.t.Add(time.Second)
	if err := r.Observe(ctx, w.ID, w.Kind, c.t, agent.Batch{
		Conversation: "conv-fresh-2", Switch: true, Events: []agent.Event{{Type: agent.Registered}},
	}); err != nil {
		t.Fatal(err)
	}
	typed(t, f, w, "text:Role brief.\nkey:C-j\nkey:C-j\ntext:Task two")
}

func TestTeamWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	r, f, _, _ := setup(t)
	repo := t.TempDir()
	// Windows marks .git/objects read-only; ensure t.TempDir() cleanup succeeds.
	t.Cleanup(func() {
		filepath.WalkDir(repo, func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				os.Chmod(p, 0o777)
			}
			return nil
		})
	})
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("hi\n"), 0o644)
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "init")

	if err := r.d.Store.UpsertProject(ctx, store.Project{ID: "gitproj", Name: "gitproj", Root: repo, Source: "api", VCS: "git"}); err != nil {
		t.Fatal(err)
	}

	// Orchestrator cannot enable Worktree.
	if err := CheckTeam(&store.Team{Members: []store.Member{
		{Role: "orchestrator", Kind: "claude", Worktree: true},
		{Role: "worker", Kind: "agy"},
	}}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("orchestrator worktree: %v", err)
	}

	tm := &store.Team{ClaudeAuto: true, Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "worker", Kind: "agy", Max: 2, Worktree: true},
	}}
	v, err := r.Create(ctx, CreateOpts{Project: "gitproj", Team: tm})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)

	// Path traversal in --worktree is refused (AGENTS.md rule 5).
	if _, err := r.AskWithOpts(ctx, o.ID, key, AskOpts{To: "worker", Text: "x", Worktree: "../escape"}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("traversal worktree: %v", err)
	}

	// Role with Worktree=true gives each new worker its own isolated worktree and branch.
	h1, err := r.Ask(ctx, o.ID, key, "worker", "Part A")
	if err != nil || h1.Worktree == "" || !strings.HasPrefix(h1.Branch, "tofu/worker-") {
		t.Fatalf("h1 worktree: %+v %v", h1, err)
	}
	// Explicit --worktree starts a second worker in that named worktree.
	h2, err := r.AskWithOpts(ctx, o.ID, key, AskOpts{To: "worker", Text: "Part B", Worktree: "feat-b"})
	if err != nil || h2.Worktree != "feat-b" || h2.Branch != "tofu/feat-b" || h2.To == h1.To {
		t.Fatalf("h2 worktree: %+v %v", h2, err)
	}
	a1, a2 := agentOf(t, r, v.ID, h1.To), agentOf(t, r, v.ID, h2.To)
	if a1.Cwd == a2.Cwd || a1.Cwd == repo || a2.Cwd == repo {
		t.Fatalf("expected isolated worktree cwds: a1=%q a2=%q repo=%q", a1.Cwd, a2.Cwd, repo)
	}

	// Both slots are taken, but the first worker is free: say where it is.
	a1.State = StateIdle
	if err := r.d.Store.UpdateAgent(ctx, a1); err != nil {
		t.Fatal(err)
	}
	r.hset(func() { r.handoffs[0].State = HandDone })
	if _, err := r.AskWithOpts(ctx, o.ID, key, AskOpts{To: "worker", Text: "Part C", Worktree: "feat-c"}); !errors.Is(err, errs.Conflict) || !strings.Contains(err.Error(), "is free, but works in worktree") {
		t.Fatalf("free in another worktree: %v", err)
	}

	// Uncommitted change in a2's worktree: TeamDiff sees it, TeamMerge refuses until committed.
	if err := os.WriteFile(filepath.Join(a2.Cwd, "feature.txt"), []byte("hello worktree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diffRes, err := r.TeamDiff(ctx, o.ID, key, h2.ID, "")
	if err != nil || diffRes.Branch != "tofu/feat-b" || len(diffRes.Files) != 1 {
		t.Fatalf("TeamDiff: %+v %v", diffRes, err)
	}
	if _, err := r.TeamMerge(ctx, o.ID, key, h2.ID, false); !errors.Is(err, errs.Conflict) || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("TeamMerge dirty: expected uncommitted Conflict, got %v", err)
	}
	// Commit inside a2's worktree.
	runGitIn := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGitIn(a2.Cwd, "add", "feature.txt")
	runGitIn(a2.Cwd, "commit", "-q", "-m", "add feature")

	// --remove refused while worker is still live.
	if _, err := r.TeamMerge(ctx, o.ID, key, h2.ID, true); !errors.Is(err, errs.Conflict) || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("TeamMerge remove while live: %v", err)
	}
	// Stop worker, then merge + remove worktree cleanly.
	if err := r.StopMember(ctx, o.ID, key, a2.ID); err != nil {
		t.Fatal(err)
	}
	mres, err := r.TeamMerge(ctx, o.ID, key, h2.ID, true)
	if err != nil || mres.Branch != "tofu/feat-b" {
		t.Fatalf("TeamMerge clean: %+v %v", mres, err)
	}
	if b, err := os.ReadFile(filepath.Join(repo, "feature.txt")); err != nil || strings.TrimSpace(string(b)) != "hello worktree" {
		t.Fatalf("merged file missing: %q %v", string(b), err)
	}
}

func TestTeamHandoffPersistenceCancelAndReasons(t *testing.T) {
	r, f, st, c := setup(t)
	warn, stop := 5.0, 10.0
	tm := &store.Team{ClaudeAuto: false, Members: []store.Member{
		{Role: "orchestrator", Kind: "claude", WarnPct: &warn, StopPct: &stop},
		{Role: "worker", Kind: "agy", Max: 1, WarnPct: &warn, StopPct: &stop},
		{Role: "reviewer", Kind: "claude", Max: 1},
	}}
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: tm})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	if o.WarnPct == nil || *o.WarnPct != 5.0 || o.StopPct == nil || *o.StopPct != 10.0 {
		t.Fatalf("orchestrator budgets not applied: warn=%v stop=%v", o.WarnPct, o.StopPct)
	}
	key := keyOf(t, f, o)

	// Invalid role budget rejected.
	badPct := -1.0
	if err := CheckTeam(&store.Team{Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "worker", Kind: "agy", StopPct: &badPct},
	}}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("negative stop_pct: %v", err)
	}

	// Pending approval handoff can be canceled, freeing the reviewer's max=1 slot.
	hr, err := r.Ask(ctx, o.ID, key, "reviewer", "Review PR")
	if err != nil || hr.State != HandApproval {
		t.Fatalf("ask reviewer: %+v %v", hr, err)
	}
	if _, err := r.Ask(ctx, o.ID, key, "reviewer", "Second review"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("slot should be held: %v", err)
	}
	canceled, err := r.CancelHandoff(ctx, o.ID, key, hr.ID)
	if err != nil || canceled.State != HandCanceled {
		t.Fatalf("cancel approval: %+v %v", canceled, err)
	}
	if _, err := r.Ask(ctx, o.ID, key, "reviewer", "Replacement review"); err != nil {
		t.Fatalf("slot should be free after cancel: %v", err)
	}

	// Worker gets role budgets and reports distinct HandNeeds reasons (auth, question, budget).
	hw, err := r.Ask(ctx, o.ID, key, "worker", "Build thing")
	if err != nil {
		t.Fatal(err)
	}
	w := agentOf(t, r, v.ID, hw.To)
	if w.WarnPct == nil || *w.WarnPct != 5.0 || w.StopPct == nil || *w.StopPct != 10.0 {
		t.Fatalf("worker budgets not applied: warn=%v stop=%v", w.WarnPct, w.StopPct)
	}
	observe(t, r, c, w.ID, agent.Registered, agent.Prompted)

	// AuthNeeded -> HandNeeds with ReasonAuth.
	observe(t, r, c, w.ID, agent.AuthNeeded)
	got, _, err := r.Wait(ctx, o.ID, key, hw.ID, time.Second)
	if err != nil || got.State != HandNeeds || got.Reason != ReasonAuth {
		t.Fatalf("auth reason: %+v %v", got, err)
	}

	// Back to working, then instant wakeup on TurnDone (< 500ms, no 1s poll lag).
	observe(t, r, c, w.ID, agent.Prompted)
	start := time.Now()
	doneCh := make(chan Handoff, 1)
	go func() {
		h, _, _ := r.Wait(ctx, o.ID, key, hw.ID, 10*time.Second)
		doneCh <- h
	}()
	time.Sleep(40 * time.Millisecond)
	observe(t, r, c, w.ID, agent.TurnDone)
	finished := <-doneCh
	if finished.State != HandDone || time.Since(start) > 800*time.Millisecond {
		t.Fatalf("instant wakeup: state=%s elapsed=%v", finished.State, time.Since(start))
	}

	// Simulated daemon restart: a fresh Registry backed by the same SQLite store
	// restores persisted handoffs (including canceled and done).
	r2 := New(Deps{
		Store: st, Mux: f, Device: "test", APIURL: "http://127.0.0.1:0",
		Commands: map[string]string{"claude": "claude", "agy": "agy"},
		Now:      func() time.Time { return c.t },
	})
	tv, err := r2.Team(ctx, o.ID, key)
	if err != nil || len(tv.Handoffs) != 3 {
		t.Fatalf("restored handoffs after restart: len=%d err=%v", len(tv.Handoffs), err)
	}
}

func TestTeamNonGitSnapshotAndLocalGitInit(t *testing.T) {
	r, f, _, c := setup(t)
	dir := t.TempDir()
	t.Cleanup(func() {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				os.Chmod(p, 0o777)
			}
			return nil
		})
	})
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "src", "main.luau"), []byte("print('hi')\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("API_SECRET=supersecret\n"), 0o644)

	if err := r.d.Store.UpsertProject(ctx, store.Project{ID: "roblox", Name: "roblox", Root: dir, Source: "api", VCS: ""}); err != nil {
		t.Fatal(err)
	}
	v, err := r.Create(ctx, CreateOpts{Project: "roblox", Team: team(true)})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)

	// Worker generates a 3D asset on disk via shell/script (no write_file tool in transcript).
	h, err := r.Ask(ctx, o.ID, key, "frontend", "Generate sword mesh")
	if err != nil {
		t.Fatal(err)
	}
	w := agentOf(t, r, v.ID, h.To)
	observe(t, r, c, w.ID, agent.Registered, agent.Prompted)
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models", "sword.obj"), []byte("v 0 0 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	observe(t, r, c, w.ID, agent.TurnDone)

	// Wait detects models/sword.obj from the disk snapshot even without git or transcript write_file.
	got, _, err := r.Wait(ctx, o.ID, key, h.ID, time.Second)
	if err != nil || !slices.Contains(got.Files, "models/sword.obj") {
		t.Fatalf("non-git snapshot files = %v err=%v", got.Files, err)
	}

	// TeamDiff falls back cleanly to snapshot changes without git, and still blocks traversal.
	diffRes, err := r.TeamDiff(ctx, o.ID, key, h.ID, "")
	if err != nil || diffRes.Base != "snapshot" || len(diffRes.Files) != 1 || diffRes.Files[0].Path != "models/sword.obj" {
		t.Fatalf("non-git TeamDiff = %+v %v", diffRes, err)
	}
	if _, err := r.TeamDiff(ctx, o.ID, key, "", "../outside"); !errors.Is(err, errs.BadRequest) && !errors.Is(err, errs.Forbidden) {
		t.Fatalf("snapshot diff traversal should be refused: %v", err)
	}

	// Optional 1-click local git init versions lightweight files, ignores .env, and skips >5MB binaries.
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	big := make([]byte, 5<<20+1024)
	if err := os.WriteFile(filepath.Join(dir, "world.rbxl"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := project.InitGit(ctx, dir)
	if err != nil {
		t.Fatalf("InitGit: %v", err)
	}
	if !res.CreatedIgnore || res.CommittedFiles < 3 || !slices.Equal(res.SkippedLarge, []string{"world.rbxl"}) {
		t.Fatalf("InitGit result: %+v", res)
	}
	// Verify neither .env nor world.rbxl was committed to git.
	out, err := exec.Command("git", "-C", dir, "ls-files").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	tracked := string(out)
	if strings.Contains(tracked, ".env") || strings.Contains(tracked, "world.rbxl") {
		t.Fatalf("secret or heavy binary should not be committed:\n%s", tracked)
	}
	if !strings.Contains(tracked, "src/main.luau") || !strings.Contains(tracked, "models/sword.obj") {
		t.Fatalf("expected source files to be versioned:\n%s", tracked)
	}
	// Running InitGit twice returns Conflict.
	if _, err := project.InitGit(ctx, dir); !errors.Is(err, errs.Conflict) {
		t.Fatalf("InitGit twice: %v", err)
	}
}

func TestTeamNotesOwnsAndFreshDefault(t *testing.T) {
	origGrace := clearGrace
	clearGrace = 100 * time.Millisecond
	t.Cleanup(func() { clearGrace = origGrace })

	r, f, _, c := setup(t)
	tm := &store.Team{ClaudeAuto: true, Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "modeler", Kind: "agy", Owns: "models/, assets/", Max: 1},
		{Role: "ui", Kind: "agy", Owns: "src/ui/", Fresh: true, Brief: "UI brief.", Max: 1},
	}}
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: tm})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	okey := keyOf(t, f, o)

	// Start both roles so we can test cross-role notes and Fresh-per-task default.
	hm, err := r.Ask(ctx, o.ID, okey, "modeler", "Model sword")
	if err != nil {
		t.Fatal(err)
	}
	hu, err := r.Ask(ctx, o.ID, okey, "ui", "Build HUD")
	if err != nil || !hu.Fresh {
		t.Fatalf("expected Fresh=true from role default: %+v %v", hu, err)
	}
	mod := agentOf(t, r, v.ID, hm.To)
	ui := agentOf(t, r, v.ID, hu.To)
	observe(t, r, c, mod.ID, agent.Registered, agent.Prompted)
	observe(t, r, c, ui.ID, agent.Registered, agent.Prompted, agent.TurnDone)

	// Worker (modeler) pins a contract on the shared board; UI and orchestrator see it.
	n1, err := r.AddTeamNote(ctx, mod.ID, keyOf(t, f, mod), "sword.obj: scale 0.5, pivot at handle")
	if err != nil || n1.By != "modeler" {
		t.Fatalf("AddTeamNote: %+v %v", n1, err)
	}
	n2, err := r.AddSessionNote(ctx, v.ID, "Art style: low-poly medieval")
	if err != nil || n2.By != "user" {
		t.Fatalf("AddSessionNote: %+v %v", n2, err)
	}
	tv, err := r.Team(ctx, ui.ID, keyOf(t, f, ui))
	if err != nil || len(tv.Notes) != 2 || tv.Notes[0].Text != "sword.obj: scale 0.5, pivot at handle" {
		t.Fatalf("Team notes: %+v %v", tv.Notes, err)
	}
	// Sibling (ui) cannot delete modeler's note; orchestrator can.
	if err := r.DeleteTeamNote(ctx, ui.ID, keyOf(t, f, ui), n1.ID); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("sibling delete note: %v", err)
	}
	if err := r.DeleteTeamNote(ctx, o.ID, okey, n1.ID); err != nil {
		t.Fatalf("orchestrator delete note: %v", err)
	}
	if err := r.DeleteSessionNote(ctx, v.ID, n2.ID); err != nil {
		t.Fatalf("user delete note: %v", err)
	}

	// Second task to `ui` (which has Fresh=true) automatically sends /clear without passing --fresh.
	hu2, err := r.Ask(ctx, o.ID, okey, "ui", "Build inventory")
	if err != nil || !hu2.Fresh || hu2.To != ui.ID || hu2.State != HandStarting {
		t.Fatalf("auto-fresh second ask: %+v %v", hu2, err)
	}
	typed(t, f, ui, "text:/clear")
}

func TestTeamSoftPause(t *testing.T) {
	r, f, _, c := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: team(false)})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	okey := keyOf(t, f, o)

	// Start a frontend worker on an active handoff.
	h1, err := r.Ask(ctx, o.ID, okey, "frontend", "Build login form")
	if err != nil {
		t.Fatal(err)
	}
	w1 := agentOf(t, r, v.ID, h1.To)
	observe(t, r, c, w1.ID, agent.Registered, agent.Prompted)

	// Soft-pause the team so the user can intervene calmly.
	pv, err := r.SetTeamPaused(ctx, v.ID, true)
	if err != nil || !pv.Team.Paused {
		t.Fatalf("pause: %+v %v", pv.Team, err)
	}

	// While paused, stopping/finishing a turn on w1 does NOT close h1 as HandDone.
	observe(t, r, c, w1.ID, agent.TurnDone)
	tv, err := r.Team(ctx, o.ID, okey)
	if err != nil || !tv.Team.Paused {
		t.Fatalf("team view while paused: %+v %v", tv.Team, err)
	}
	if tv.Handoffs[0].State == HandDone {
		t.Fatalf("handoff closed prematurely while paused: %+v", tv.Handoffs[0])
	}

	// New delegations from orchestrator are queued as HandPaused without starting agents.
	h2, err := r.Ask(ctx, o.ID, okey, "reviewer", "Check auth")
	if err != nil || h2.State != HandPaused || h2.To != "" {
		t.Fatalf("ask while paused: %+v %v", h2, err)
	}
	// Clear / Stop are refused while paused.
	if err := r.ClearMember(ctx, o.ID, okey, w1.ID); !errors.Is(err, errs.Conflict) {
		t.Fatalf("clear while paused: %v", err)
	}
	if err := r.StopMember(ctx, o.ID, okey, w1.ID); !errors.Is(err, errs.Conflict) {
		t.Fatalf("stop while paused: %v", err)
	}

	// Resume releases queued handoffs (Claude without auto goes to HandApproval)
	// and settles w1's idle handoff cleanly to HandDone.
	rv, err := r.SetTeamPaused(ctx, v.ID, false)
	if err != nil || rv.Team.Paused {
		t.Fatalf("resume: %+v %v", rv.Team, err)
	}
	tv, err = r.Team(ctx, o.ID, okey)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, h := range tv.Handoffs {
		states[h.ID] = h.State
	}
	if states[h1.ID] != HandDone {
		t.Fatalf("h1 after resume: want %s, got %s", HandDone, states[h1.ID])
	}
	if states[h2.ID] != HandApproval {
		t.Fatalf("h2 (claude) after resume: want %s, got %s", HandApproval, states[h2.ID])
	}
}

// A wait goes on while the user answers a worker's question (ADR 0049).
func TestWaitOutlastsAShortQuestion(t *testing.T) {
	r, f, st, _ := setup(t)
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Team: &store.Team{Members: []store.Member{
		{Role: "orchestrator", Kind: "claude"},
		{Role: "worker", Kind: "agy"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	o := v.Agents[0]
	key := keyOf(t, f, o)
	h, err := r.Ask(ctx, o.ID, key, "worker", "Do it")
	if err != nil {
		t.Fatal(err)
	}
	r.hset(func() { r.handoffs[0].State = HandWorking })
	w := agentOf(t, r, v.ID, h.To)
	w.State = StateNeedsInput
	if err := st.UpdateAgent(ctx, w); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		grace   time.Duration
		outlast bool
	}{{time.Minute, true}, {-1, false}} {
		r.grace = c.grace
		began := time.Now()
		got, _, err := r.Wait(ctx, o.ID, key, h.ID, time.Second)
		if err != nil || got.State != HandNeeds || got.Reason != ReasonQuestion {
			t.Fatalf("wait: %+v %v", got, err)
		}
		if whole := time.Since(began) >= 900*time.Millisecond; whole != c.outlast {
			t.Errorf("grace %v: waited %v", c.grace, time.Since(began))
		}
	}
}
