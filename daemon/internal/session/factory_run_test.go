package session

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// lateMux has something happen between the panes being read and the answer.
type lateMux struct {
	*mux.Fake
	after func()
}

func (m *lateMux) ListPanes(ctx context.Context) ([]mux.Pane, error) {
	panes, err := m.Fake.ListPanes(ctx)
	if f := m.after; f != nil {
		m.after = nil
		f()
	}
	return panes, err
}

// An agent started while the panes are being listed is not in the list, but
// it runs.
func TestReconcileKeepsAnAgentStartedMeanwhile(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.UpsertProject(ctx, store.Project{ID: "proj", Root: t.TempDir(), Source: store.SourceAPI})
	m := &lateMux{Fake: mux.NewFake()}
	r := New(Deps{Store: st, Mux: m, Commands: map[string]string{"claude": "claude"}})
	var v View
	m.after = func() {
		if v, err = r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"}); err != nil {
			t.Error(err)
		}
	}
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	a, err := st.GetAgent(ctx, v.Agents[0].ID)
	if err != nil || a.EndedAt != 0 {
		t.Fatalf("ended at birth: %+v %v", a, err)
	}
	// Once it is really gone it ends, seen by a list or not.
	if err := m.KillSession(ctx, a.MuxSession); err != nil {
		t.Fatal(err)
	}
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ = st.GetAgent(ctx, a.ID); a.EndedAt == 0 {
		t.Fatal("a gone agent must end")
	}
}

// Claude draws its trust dialog twice while it starts, the second time with
// the cursor back on "No, exit".
func TestTrustSurvivesARedraw(t *testing.T) {
	r, f, a := dialogSetup(t, "claude")
	dialog := menu("Do you trust this folder?", false, "No, exit", "Yes, I trust this folder")
	looks, base := 0, 0
	f.Draw(a.MuxSession, func(in []string) string {
		if len(in) == 0 {
			return dialog(in)
		}
		if looks++; looks == 4 {
			base = len(in) // drawn anew: the keys so far are forgotten
		}
		return dialog(in[base:])
	})
	p, err := r.Prompt(ctx, a.SessionID, a.ID)
	if err != nil || p == nil {
		t.Fatalf("%+v %v", p, err)
	}
	r.autoTrustConfirm(a, p.ID, 1)
	if got := inputs(f, a); !reflect.DeepEqual(got, []string{"key:Down", "key:Down", "key:Enter"}) {
		t.Fatalf("%v", got)
	}
}

func TestOwnTool(t *testing.T) {
	req := func(name, server, tool string) acp.RequestPermissionParams {
		return acp.RequestPermissionParams{ToolCall: acp.SessionUpdate{Name: name, RawInput: map[string]any{"ServerName": server, "ToolName": tool}}}
	}
	for _, tc := range []struct{ name, server, tool, want string }{
		{"call_mcp_tool", "tofu", "task_ready", "task_ready"},
		{"", "tofu_b504bf5a", "task_done", "task_done"},
		{"run_command", "tofu", "task_ready", ""},
		{"call_mcp_tool", "tofu_evil", "task_ready", ""},
		{"call_mcp_tool", "github", "task_ready", ""},
		{"call_mcp_tool", "tofu", "team_compose", ""},
		{"call_mcp_tool", "tofu", "anything", ""},
	} {
		if got := ownTool(req(tc.name, tc.server, tc.tool)); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

func TestFactoryAllowsOwnTools(t *testing.T) {
	r, _, st, _ := setup(t)
	allowed := func(factory bool, mode, tool string) bool {
		t.Helper()
		o := CreateOpts{Project: "proj", Agent: "claude", Mode: mode}
		if factory {
			o.Factory = &store.FactoryConfig{Enabled: true}
		}
		v, err := r.Create(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.GetAgent(ctx, v.Agents[0].ID); err != nil {
			t.Fatal(err)
		}
		s := &acpSession{reg: r, sessionID: v.ID, agentID: v.Agents[0].ID}
		return s.ownToolAllowed(acp.RequestPermissionParams{ToolCall: acp.SessionUpdate{
			Name: "call_mcp_tool", RawInput: map[string]any{"ServerName": "tofu", "ToolName": tool}}})
	}
	for _, tc := range []struct {
		factory bool
		mode    string
		tool    string
		want    bool
	}{
		{true, "auto", "task_ready", true},
		{true, "auto", "task_done", true},
		{true, "accept-edits", "task_claim", true},
		{true, "accept-edits", "task_done", false}, // runs a command
		{false, "auto", "task_ready", false},       // the user is there to answer
	} {
		if got := allowed(tc.factory, tc.mode, tc.tool); got != tc.want {
			t.Errorf("%+v: %v", tc, got)
		}
	}
	if allowOnce([]acp.PermissionOption{{OptionID: "deny", Kind: "reject_once"}}) != "" {
		t.Error("nothing to allow")
	}
}
