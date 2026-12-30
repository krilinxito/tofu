// Package acp implements a zero-dependency Go client for the Agent Client
// Protocol (ACP v1) over newline-delimited JSON-RPC 2.0 stdio, plus a compact
// adapter for `codex app-server` (ADR 0037).
package acp

import (
	"context"
	"encoding/json"
	"fmt"
)

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("acp rpc error %d: %s", e.Code, e.Message)
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// InitializeParams is sent on connection start.
type InitializeParams struct {
	ProtocolVersion    int            `json:"protocolVersion"`
	ClientCapabilities map[string]any `json:"clientCapabilities"`
	ClientInfo         ClientInfo     `json:"clientInfo"`
}

type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// InitializeResult is returned by the ACP server on initialize.
type InitializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
	AgentInfo         AgentInfo         `json:"agentInfo"`
}

type AgentInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type AgentCapabilities struct {
	LoadSession        bool            `json:"loadSession"`
	PromptCapabilities json.RawMessage `json:"promptCapabilities,omitempty"`
	MCPCapabilities    json.RawMessage `json:"mcpCapabilities,omitempty"`
	Meta               map[string]any  `json:"_meta,omitempty"`
}

// PromptCapabilities describes which non-text content blocks the ACP server
// accepts inside session/prompt requests.
type PromptCapabilities struct {
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
}

func (c AgentCapabilities) promptCaps() PromptCapabilities {
	var pc PromptCapabilities
	if len(c.PromptCapabilities) > 0 {
		_ = json.Unmarshal(c.PromptCapabilities, &pc)
	}
	return pc
}

// SupportsImage reports whether session/prompt accepts native image blocks.
func (c AgentCapabilities) SupportsImage() bool { return c.promptCaps().Image }

// SupportsAudio reports whether session/prompt accepts native audio blocks.
func (c AgentCapabilities) SupportsAudio() bool { return c.promptCaps().Audio }

// SupportsEmbeddedContext reports whether session/prompt accepts native resource blocks.
func (c AgentCapabilities) SupportsEmbeddedContext() bool { return c.promptCaps().EmbeddedContext }

// SupportsSystemPromptAppend reports whether the server advertises
// `_meta.antigravity.systemPrompt.append: true`.
func (c AgentCapabilities) SupportsSystemPromptAppend() bool {
	agy, ok := c.Meta["antigravity"].(map[string]any)
	if !ok {
		return false
	}
	sp, ok := agy["systemPrompt"].(map[string]any)
	if !ok {
		return false
	}
	v, _ := sp["append"].(bool)
	return v
}

// EnvVar is a single environment variable entry in ACP's MCPServer config.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// MCPServer configures a per-session stdio MCP server injected via session/new.
type MCPServer struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []EnvVar `json:"env,omitempty"`
	// Allowed are the tools that need no permission, for the agents that take
	// that with the server (Codex).
	Allowed []string `json:"-"`
}

// SessionNewParams creates a new session inside a multiplexed ACP server.
type SessionNewParams struct {
	Cwd        string         `json:"cwd"`
	MCPServers []MCPServer    `json:"mcpServers"`
	Meta       map[string]any `json:"_meta,omitempty"`
}

// WithAntigravitySystemPromptAppend attaches `_meta.antigravity.systemPrompt.append`
// when appendText is non-empty.
func (p *SessionNewParams) WithAntigravitySystemPromptAppend(appendText string) {
	if appendText == "" {
		return
	}
	if p.Meta == nil {
		p.Meta = map[string]any{}
	}
	p.Meta["antigravity"] = map[string]any{
		"systemPrompt": map[string]any{
			"append": appendText,
		},
	}
}

// ConfigOptionSelectValue is one selectable option in a ConfigOption.
type ConfigOptionSelectValue struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ConfigOption is a live-configurable option (model, thought_level, mode).
type ConfigOption struct {
	ID           string                    `json:"id"`
	Name         string                    `json:"name"`
	Category     string                    `json:"category,omitempty"`
	Type         string                    `json:"type,omitempty"`
	CurrentValue string                    `json:"currentValue"`
	Options      []ConfigOptionSelectValue `json:"options,omitempty"`
}

// SessionNewResult is returned by session/new and session/resume.
type SessionNewResult struct {
	SessionID     string         `json:"sessionId"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
	Models        *struct {
		CurrentModelID string `json:"currentModelId"`
	} `json:"models,omitempty"`
	Modes *struct {
		CurrentModeID string `json:"currentModeId"`
	} `json:"modes,omitempty"`
}

// SessionResumeParams resumes a previously closed or detached session.
type SessionResumeParams struct {
	SessionID  string      `json:"sessionId"`
	Cwd        string      `json:"cwd"`
	MCPServers []MCPServer `json:"mcpServers"`
}

// SessionCloseParams closes a session inside the multiplexed server.
type SessionCloseParams struct {
	SessionID string `json:"sessionId"`
}

// EmbeddedResource carries inline UTF-8 file text inside an ACP `resource` block.
type EmbeddedResource struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

// ContentBlock is one input block in session/prompt (text, image, audio, or resource).
type ContentBlock struct {
	Type     string            `json:"type"`
	Text     string            `json:"text,omitempty"`
	Data     string            `json:"data,omitempty"`
	MimeType string            `json:"mimeType,omitempty"`
	Resource *EmbeddedResource `json:"resource,omitempty"`
}

// SessionPromptParams sends a user turn to an ACP session.
type SessionPromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

// TurnUsage holds token counts reported in usage_update or session/prompt results.
type TurnUsage struct {
	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	CachedReadTokens  int64 `json:"cachedReadTokens"`
	CachedWriteTokens int64 `json:"cachedWriteTokens"`
	ThoughtTokens     int64 `json:"thoughtTokens"`
	TotalTokens       int64 `json:"totalTokens"`
}

// SessionPromptResult is returned when a turn finishes.
type SessionPromptResult struct {
	StopReason string     `json:"stopReason"`
	Usage      *TurnUsage `json:"usage,omitempty"`
}

// SessionCancelParams interrupts an active turn.
type SessionCancelParams struct {
	SessionID string `json:"sessionId"`
}

// SessionSetConfigOptionParams updates model, thought_level, or mode live.
type SessionSetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

// SessionSetConfigOptionResult returns the updated config options.
type SessionSetConfigOptionResult struct {
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

// AvailableCommand is one slash command or skill advertised by the agent.
type AvailableCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// PlanEntry is one step in an ACP `plan` session update.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status"` // pending | in_progress | completed
}

// ToolContentItem wraps text/diff output inside a tool_call_update.
type ToolContentItem struct {
	Type    string `json:"type"`
	Content *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content,omitempty"`
	Text    string `json:"text,omitempty"`
	Path    string `json:"path,omitempty"`
	OldText string `json:"oldText,omitempty"`
	NewText string `json:"newText,omitempty"`
}

// Cost is what a conversation cost up to now, in a usage_update.
type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// SessionUpdate is the payload inside a `session/update` notification.
type SessionUpdate struct {
	SessionUpdate     string             `json:"sessionUpdate"`
	MessageID         string             `json:"messageId,omitempty"`
	Title             string             `json:"title,omitempty"`
	Content           json.RawMessage    `json:"content,omitempty"`
	ToolCallID        string             `json:"toolCallId,omitempty"`
	Name              string             `json:"name,omitempty"`
	Kind              string             `json:"kind,omitempty"`
	Status            string             `json:"status,omitempty"`
	Args              map[string]any     `json:"args,omitempty"`
	RawInput          map[string]any     `json:"rawInput,omitempty"`
	RawOutput         map[string]any     `json:"rawOutput,omitempty"`
	Entries           []PlanEntry        `json:"entries,omitempty"`
	AvailableCommands []AvailableCommand `json:"availableCommands,omitempty"`
	ConfigOptions     []ConfigOption     `json:"configOptions,omitempty"`
	CurrentModeID     string             `json:"currentModeId,omitempty"`
	Used              int64              `json:"used,omitempty"`
	Size              int64              `json:"size,omitempty"`
	Cost              *Cost              `json:"cost,omitempty"`
	Call              *TurnUsage         `json:"-"` // what one call to the model used, when the agent says it before the turn ends
	Meta              map[string]any     `json:"_meta,omitempty"`
}

// TextContent extracts the text string from a chunk update's content object.
func (u SessionUpdate) TextContent() string {
	if len(u.Content) == 0 {
		return ""
	}
	var obj struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(u.Content, &obj) == nil && obj.Text != "" {
		return obj.Text
	}
	return ""
}

// ToolContentItems decodes the content array on a tool_call_update.
func (u SessionUpdate) ToolContentItems() []ToolContentItem {
	if len(u.Content) == 0 || u.Content[0] != '[' {
		return nil
	}
	var items []ToolContentItem
	if json.Unmarshal(u.Content, &items) != nil {
		return nil
	}
	return items
}

// AntigravityTurnUsage extracts `_meta.antigravity.turnUsage` if present.
func (u SessionUpdate) AntigravityTurnUsage() *TurnUsage {
	agy, ok := u.Meta["antigravity"].(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := agy["turnUsage"]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var tu TurnUsage
	if json.Unmarshal(b, &tu) != nil {
		return nil
	}
	return &tu
}

// SessionUpdateNotification is the params object of a `session/update` notification.
type SessionUpdateNotification struct {
	SessionID string        `json:"sessionId"`
	Update    SessionUpdate `json:"update"`
}

// PermissionOption is one choice offered in `session/request_permission`.
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
}

// RequestPermissionParams is sent by the server when a tool needs approval.
type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  SessionUpdate      `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// PermissionOutcome is the client's decision for `session/request_permission`.
type PermissionOutcome struct {
	Outcome  string `json:"outcome"`            // "selected" | "cancelled"
	OptionID string `json:"optionId,omitempty"` // required when outcome == "selected"
}

// PermissionResponse is the JSON-RPC result for `session/request_permission`.
type PermissionResponse struct {
	Outcome PermissionOutcome `json:"outcome"`
}

// SessionSink receives asynchronous events for a single bound session.
type SessionSink interface {
	OnUpdate(u SessionUpdate)
	OnPermission(ctx context.Context, req RequestPermissionParams) PermissionOutcome
	OnExit(err error)
}

// Driver is the common interface implemented by standard ACP servers
// (`agy acp`, `opencode acp`, `codex-acp`) and the `codex app-server` adapter.
type Driver interface {
	Initialize(ctx context.Context) (InitializeResult, error)
	SessionNew(ctx context.Context, p SessionNewParams) (SessionNewResult, error)
	SessionResume(ctx context.Context, p SessionResumeParams) (SessionNewResult, error)
	SessionClose(ctx context.Context, sessionID string) error
	SessionPrompt(ctx context.Context, p SessionPromptParams) (SessionPromptResult, error)
	SessionCancel(ctx context.Context, sessionID string) error
	SetConfigOption(ctx context.Context, sessionID, configID, value string) ([]ConfigOption, error)
	BindSession(sessionID string, sink SessionSink)
	UnbindSession(sessionID string)
	Capabilities() InitializeResult
	Alive() bool
	Done() <-chan struct{}
	Close() error
}
