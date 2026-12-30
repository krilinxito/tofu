package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// codexThread is what one Codex conversation runs with. Codex takes the model,
// effort and permissions with each turn, so Tofu keeps the chosen ones.
type codexThread struct {
	model, effort string         // what Codex started it with
	workspace     map[string]any // the sandbox the user's configuration gives, if it lets write

	setModel, setEffort, setMode string // chosen in Tofu, "" = as Codex is configured

	turnID    string
	lastTotal int64 // tokens of the whole conversation, to skip repeated reports
	items     map[string]codexItem
}

type codexThreadResult struct {
	Thread struct {
		ID string `json:"id"`
	} `json:"thread"`
	ThreadID string         `json:"threadId"`
	Model    string         `json:"model"`
	Effort   string         `json:"reasoningEffort"`
	Sandbox  map[string]any `json:"sandbox"`
}

// CodexModel is a model the account may use.
type CodexModel struct {
	ID            string `json:"id"`
	DisplayName   string `json:"displayName"`
	Hidden        bool   `json:"hidden"`
	IsDefault     bool   `json:"isDefault"`
	DefaultEffort string `json:"defaultReasoningEffort"`
	Efforts       []struct {
		ID string `json:"reasoningEffort"`
	} `json:"supportedReasoningEfforts"`
}

// mcpToolTimeout is how long, in seconds, Codex waits for one of Tofu's tools:
// team_wait answers when another agent is done, long after Codex's usual minute.
const mcpToolTimeout = 3600

// codexMCPConfig is the part of Codex's configuration that connects a thread
// to its own MCP servers. It holds only for that thread: no file is written.
func codexMCPConfig(servers []MCPServer) map[string]any {
	if len(servers) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, s := range servers {
		env := map[string]string{}
		for _, e := range s.Env {
			env[e.Name] = e.Value
		}
		tools := map[string]any{}
		for _, t := range s.Allowed {
			tools[t] = map[string]any{"approval_mode": "approve"}
		}
		out[s.Name] = map[string]any{
			"command": s.Command, "args": s.Args, "env": env,
			"tool_timeout_sec": mcpToolTimeout, "tools": tools,
		}
	}
	return map[string]any{"mcp_servers": out}
}

// codexPolicy is what a permission mode means to Codex: when it asks, who
// answers and what its sandbox lets it do without asking. Where Codex has no
// sandbox set up (Windows, by default) it takes "workspaceWrite" as read-only
// and asks before each change.
func codexPolicy(mode string, workspace map[string]any) map[string]any {
	if workspace == nil {
		workspace = map[string]any{
			"type": "workspaceWrite", "writableRoots": []string{}, "networkAccess": false,
			"excludeTmpdirEnvVar": false, "excludeSlashTmp": false,
		}
	}
	switch mode {
	case "default":
		return map[string]any{"approvalPolicy": "on-request", "approvalsReviewer": "user", "sandboxPolicy": workspace}
	case "auto": // Codex's own reviewer answers instead of the user
		return map[string]any{"approvalPolicy": "on-request", "approvalsReviewer": "auto_review", "sandboxPolicy": workspace}
	case "plan":
		return map[string]any{
			"approvalPolicy": "on-request", "approvalsReviewer": "user",
			"sandboxPolicy": map[string]any{"type": "readOnly", "networkAccess": false},
		}
	case "bypass":
		return map[string]any{
			"approvalPolicy": "never", "approvalsReviewer": "user",
			"sandboxPolicy": map[string]any{"type": "dangerFullAccess"},
		}
	}
	return map[string]any{} // as the user configured Codex
}

// turnSettings is what a turn is sent with.
func (c *CodexAppServerClient) turnSettings(id string) map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.threads[id]
	if t == nil {
		return map[string]any{}
	}
	out := codexPolicy(t.setMode, t.workspace)
	// A turn's settings hold for the next ones too, so going back to the
	// first model has to be said.
	if model := cmp.Or(t.setModel, t.model); model != "" {
		out["model"] = model
	}
	if effort := c.effortLocked(t); effort != "" {
		out["effort"] = effort
	}
	return out
}

// effortLocked is the effort a thread's next turn uses, "" if unknown.
// Called with c.mu held.
func (c *CodexAppServerClient) effortLocked(t *codexThread) string {
	m := c.modelLocked(cmp.Or(t.setModel, t.model))
	if t.setEffort != "" && (m == nil || m.takes(t.setEffort)) {
		return t.setEffort
	}
	if t.effort != "" && (m == nil || m.takes(t.effort)) {
		return t.effort
	}
	if m != nil {
		return m.DefaultEffort
	}
	return ""
}

func (c *CodexAppServerClient) modelLocked(id string) *CodexModel {
	if i := slices.IndexFunc(c.models, func(m CodexModel) bool { return m.ID == id }); i >= 0 {
		return &c.models[i]
	}
	return nil
}

func (m *CodexModel) takes(effort string) bool {
	return len(m.Efforts) == 0 || slices.ContainsFunc(m.Efforts, func(e struct {
		ID string `json:"reasoningEffort"`
	}) bool {
		return e.ID == effort
	})
}

// SetConfigOption chooses the model, effort or permission mode of a thread's
// next turns. An empty value goes back to what Codex is configured with.
func (c *CodexAppServerClient) SetConfigOption(_ context.Context, sessionID, configID, value string) ([]ConfigOption, error) {
	c.mu.Lock()
	t := c.threads[sessionID]
	if t == nil {
		c.mu.Unlock()
		return nil, fmt.Errorf("codex: no open thread %s", sessionID)
	}
	switch configID {
	case "model":
		t.setModel = value
	case "effort", "thought_level":
		t.setEffort = value
	case "mode":
		t.setMode = value
	default:
		c.mu.Unlock()
		return nil, fmt.Errorf("codex: no option %q", configID)
	}
	c.mu.Unlock()
	return c.options(sessionID), nil
}

// options describes a thread's settings the way ACP agents do.
func (c *CodexAppServerClient) options(id string) []ConfigOption {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.threads[id]
	if t == nil {
		return nil
	}
	model := ConfigOption{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cmp.Or(t.setModel, t.model)}
	for _, m := range c.models {
		if !m.Hidden {
			model.Options = append(model.Options, ConfigOptionSelectValue{Value: m.ID, Name: cmp.Or(m.DisplayName, m.ID)})
		}
	}
	effort := ConfigOption{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: c.effortLocked(t)}
	if m := c.modelLocked(model.CurrentValue); m != nil {
		for _, e := range m.Efforts {
			effort.Options = append(effort.Options, ConfigOptionSelectValue{Value: e.ID, Name: e.ID})
		}
	}
	return []ConfigOption{model, effort, {ID: "mode", Name: "Mode", Category: "mode", Type: "select", CurrentValue: t.setMode}}
}

// Models lists the models the account may use, without the hidden ones.
func (c *CodexAppServerClient) Models(ctx context.Context) []CodexModel {
	c.loadModels(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(c.models), func(m CodexModel) bool { return m.Hidden || m.ID == "" })
}

func (c *CodexAppServerClient) loadModels(ctx context.Context) {
	c.mu.Lock()
	known := len(c.models) > 0
	c.mu.Unlock()
	if known {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second) // an agent can start without it
	defer cancel()
	var out struct {
		Data []CodexModel `json:"data"`
	}
	if err := c.call(ctx, "model/list", map[string]any{}, &out); err != nil {
		slog.Debug("codex: model list", "err", err)
		return
	}
	c.mu.Lock()
	c.models = out.Data
	c.mu.Unlock()
}

// OnQuota has f called, each time in its own goroutine, when Codex says how
// much of the account's windows is used.
func (c *CodexAppServerClient) OnQuota(f func([]agent.Quota)) {
	c.mu.Lock()
	c.onQuota = f
	c.mu.Unlock()
}

// Quota asks how much of the account's windows is used. It spends nothing.
func (c *CodexAppServerClient) Quota(ctx context.Context) ([]agent.Quota, error) {
	var raw json.RawMessage
	if err := c.call(ctx, "account/rateLimits/read", nil, &raw); err != nil {
		return nil, err
	}
	return agent.ParseCodexQuota(raw), nil
}

// CodexOnce runs f with a Codex app-server of its own, which ends after it:
// for questions about the account while no Codex agent is running.
func CodexOnce(ctx context.Context, binary string, f func(*CodexAppServerClient) error) error {
	c, err := StartCodexAppServer(ctx, binary, "", nil, nil)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.Initialize(ctx); err != nil {
		return err
	}
	return f(c)
}
