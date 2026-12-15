package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// transcriptAt reports a transcript for an agent, as Claude's SessionStart
// does, and writes the given lines to it ("" = the file isn't there yet).
func transcriptAt(t *testing.T, r *Registry, agentID, lines string) string {
	t.Helper()
	if len(r.d.Transcripts) == 0 {
		r.d.Transcripts = transcript.Dirs{t.TempDir()}
	}
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if err != nil {
		t.Fatal(err)
	}
	conv := "0f9b0a52-31f5-4e0c-9b62-" + Short(agentID) + "000000"
	path := filepath.Join(r.d.Transcripts[0], conv+".jsonl")
	if lines != "" {
		if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Observe(ctx, agentID, a.Kind, r.d.Now(), agent.Batch{Conversation: conv, Transcript: path,
		Events: []agent.Event{{Type: agent.Registered}}}); err != nil {
		t.Fatal(err)
	}
	return path
}

const userLine = `{"type":"user","message":{"content":"hello"}}` + "\n"

// converse gives an agent a conversation with a message in it.
func converse(t *testing.T, r *Registry, agentID string) {
	t.Helper()
	transcriptAt(t, r, agentID, userLine)
}

func gone(t *testing.T, r *Registry, id string) bool {
	t.Helper()
	_, err := r.Get(ctx, id)
	if err != nil && !errors.Is(err, errs.NotFound) {
		t.Fatal(err)
	}
	return err != nil
}

func TestEndForgetsSessionsWhereNothingHappened(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, r *Registry, v View)
		kept  bool
	}{
		{"agent never started a conversation", func(*testing.T, *Registry, View) {}, false},
		// Claude reports its transcript at start, but writes it with the first message.
		{"transcript reported, never written", func(t *testing.T, r *Registry, v View) { transcriptAt(t, r, v.Agents[0].ID, "") }, false},
		{"transcript without messages", func(t *testing.T, r *Registry, v View) { transcriptAt(t, r, v.Agents[0].ID, "\n\n") }, false},
		{"a message was sent", func(t *testing.T, r *Registry, v View) { converse(t, r, v.Agents[0].ID) }, true},
		{"tokens were used", func(t *testing.T, r *Registry, v View) {
			r.d.Store.PutUsage(ctx, store.Usage{AgentID: v.Agents[0].ID, Use: store.Use{Tokens: agent.Tokens{Output: 12}}})
		}, true},
		{"transcript Tofu may not read", func(t *testing.T, r *Registry, v View) {
			r.Observe(ctx, v.Agents[0].ID, "claude", r.d.Now(), agent.Batch{Conversation: "0f9b0a52-31f5-4e0c-9b62-000000000009",
				Transcript: filepath.Join(t.TempDir(), "elsewhere.jsonl"), Events: []agent.Event{{Type: agent.Registered}}})
		}, true},
		{"one of two agents talked", func(t *testing.T, r *Registry, v View) {
			r.AddAgent(ctx, v.ID, AddOpts{Kind: "shell"})
			converse(t, r, v.Agents[0].ID)
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _, _, _ := setup(t)
			v, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
			if err != nil {
				t.Fatal(err)
			}
			c.setup(t, r, v)
			e, err := r.End(ctx, v.ID)
			if err != nil || e.State != StateEnded {
				t.Fatalf("end: %+v %v", e, err)
			}
			if gone(t, r, v.ID) == c.kept {
				t.Fatalf("kept = %v, want %v", !c.kept, c.kept)
			}
		})
	}
}

func TestStoppingTheLastAgentForgetsAnEmptySession(t *testing.T) {
	r, f, _, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	sh, _ := r.AddAgent(ctx, v.ID, AddOpts{Kind: "shell"})
	if _, err := r.KillAgent(ctx, v.ID, sh.ID); err != nil || gone(t, r, v.ID) {
		t.Fatal("one agent left: the session stays", err)
	}
	if _, ok := f.Get(sh.MuxSession); ok {
		t.Fatal("the shell should be stopped")
	}
	if _, err := r.KillAgent(ctx, v.ID, v.Agents[0].ID); err != nil || !gone(t, r, v.ID) {
		t.Fatal("the last one stopped with nothing said: the session goes", err)
	}
	if _, ok := f.Get(v.Agents[0].MuxSession); ok {
		t.Fatal("claude should be stopped")
	}
}

func TestEndedByItselfForgottenAfterGrace(t *testing.T) {
	r, f, _, c := setup(t)
	_, changes, cancel, err := r.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	empty, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	talked, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	converse(t, r, talked.Agents[0].ID)
	f.Remove(empty.Agents[0].MuxSession) // both agents exited
	f.Remove(talked.Agents[0].MuxSession)
	r.Reconcile(ctx)
	if gone(t, r, empty.ID) || gone(t, r, talked.ID) {
		t.Fatal("kept during the grace")
	}
	c.t = c.t.Add(emptyGrace)
	r.Reconcile(ctx)
	if !gone(t, r, empty.ID) || gone(t, r, talked.ID) {
		t.Fatal("after the grace only the empty session goes")
	}
	deleted := false
	for len(changes) > 0 {
		e := <-changes
		deleted = deleted || (e.Type == EventDeleted && e.ID == empty.ID)
	}
	if !deleted {
		t.Fatal("clients must hear of it")
	}
	// The registry forgets what it was waiting for.
	if len(r.ended) != 0 {
		t.Fatalf("%v", r.ended)
	}
}

// An agent the multiplexer failed to list for a moment comes back; its
// session must still be there.
func TestRevivedWithinGraceIsKept(t *testing.T) {
	r, f, _, c := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	p, _ := f.Get(v.Agents[0].MuxSession)
	f.Remove(p.SessionName)
	r.Reconcile(ctx)
	f.Add(p.Pane)
	r.Reconcile(ctx)
	c.t = c.t.Add(2 * emptyGrace)
	r.Reconcile(ctx)
	if g, err := r.Get(ctx, v.ID); err != nil || g.EndedAt != 0 {
		t.Fatalf("revived session lost: %+v %v", g, err)
	}
}

func TestAddAgentFailureForgetsEmptySession(t *testing.T) {
	r, f, _, _ := setup(t)
	v, _ := r.Create(ctx, CreateOpts{Project: "proj"})
	f.Fail = errors.New("boom")
	if _, err := r.AddAgent(ctx, v.ID, AddOpts{Kind: "claude"}); err == nil {
		t.Fatal("want error")
	}
	if !gone(t, r, v.ID) {
		t.Fatal("kept")
	}
}

// Sessions that ended empty before the rule, or whose wait was lost in a
// restart, are swept with the hourly pruning; recent ones get their grace.
func TestForgetEmptySweepsHistory(t *testing.T) {
	r, _, st, c := setup(t)
	old := store.Session{ID: NewULID(c.t), ProjectID: "proj", CreatedAt: c.t.Unix(), UpdatedAt: c.t.Unix(), EndedAt: c.t.Unix()}
	st.InsertSession(ctx, old)
	st.InsertAgent(ctx, store.Agent{ID: NewULID(c.t), SessionID: old.ID, Kind: "claude", State: StateEnded, EndedAt: c.t.Unix()})
	talked, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	converse(t, r, talked.Agents[0].ID)
	r.End(ctx, talked.ID)
	live, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	c.t = c.t.Add(emptyGrace)
	fresh := store.Session{ID: NewULID(c.t), ProjectID: "proj", CreatedAt: c.t.Unix(), UpdatedAt: c.t.Unix(), EndedAt: c.t.Unix()}
	st.InsertSession(ctx, fresh)

	if n, err := r.ForgetEmpty(ctx); err != nil || n != 1 {
		t.Fatalf("forgot %d %v", n, err)
	}
	if !gone(t, r, old.ID) || gone(t, r, talked.ID) || gone(t, r, live.ID) || gone(t, r, fresh.ID) {
		t.Fatal("only the old empty session goes")
	}
	c.t = c.t.Add(emptyGrace)
	if n, _ := r.ForgetEmpty(ctx); n != 1 || !gone(t, r, fresh.ID) {
		t.Fatal("after its grace the other one goes too")
	}
}
