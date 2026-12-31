package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// Agent is one agent process (claude | agy | shell) inside a session.
type Agent struct {
	ID         string `json:"id"`
	SessionID  string `json:"session"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	Attention  bool   `json:"attention"`
	MuxSession string `json:"mux_session"`
	MuxWindow  string `json:"mux_window"`
	MuxPane    string `json:"mux_pane"`
	Cwd        string `json:"cwd"`
	// Conversation is the agent's own id for what it is working on (Claude
	// session_id, agy conversationId); Transcript is its log file.
	Conversation string `json:"conversation,omitempty"`
	Transcript   string `json:"-"`
	// Task is what the user gave it to do when adding it; Worktree and
	// Branch where it works, if not in the project's own checkout.
	Task     string `json:"task,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Branch   string `json:"branch,omitempty"`
	// Model and Effort it was started with ("" = the agent's own default);
	// Role is its part in the session's team (DESIGN §9.7), "" for none.
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Mode    string `json:"mode,omitempty"` // permission mode launched with (e.g. bypass, auto, accept-edits)
	Role    string `json:"role,omitempty"`
	Runtime string `json:"runtime,omitempty"` // "pty" (default) | "acp" (ADR 0037)
	// TeamKey is the SHA-256 of the key the agent was started with
	// (TOFU_TEAM_KEY), which `tofu team` sends back (ADR 0024).
	TeamKey string `json:"-"`
	// NeedsBrief: its context was cleared, so the next message it gets starts
	// with who it is (ADR 0054). Set with SetNeedsBrief, not UpdateAgent.
	NeedsBrief bool `json:"-"`
	// Budget in percent of the 5-hour and weekly windows (DESIGN §18); nil = the default.
	WarnPct     *float64 `json:"-"`
	StopPct     *float64 `json:"-"`
	SubWarnPct  *float64 `json:"-"`
	WeekWarnPct *float64 `json:"-"`
	WeekStopPct *float64 `json:"-"`
	// AccountStopPct stops it once the whole account used this much of the
	// 5-hour window, whoever used it; nil = its session's Factory cap.
	AccountStopPct *float64 `json:"-"`
	// StopTokens and StopUSD stop an agent whose provider reports no quota
	// (ADR 0051); nil = no limit.
	StopTokens *int64   `json:"-"`
	StopUSD    *float64 `json:"-"`
	// CostUSD is what it cost, as it reports; CostConv, the part of its
	// current conversation.
	CostUSD  float64 `json:"cost_usd,omitempty"`
	CostConv float64 `json:"-"`
	// Stopped: it reached its budget, and Tofu refuses to send it anything.
	Stopped bool `json:"stopped,omitempty"`
	// Alert is a budget warning the user hasn't seen: "warn" (the agent's)
	// or "sub" (one of its subagents').
	Alert     string `json:"alert,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	EndedAt   int64  `json:"ended_at,omitempty"`
	// Filled in by the session registry.
	Subagents []Subagent `json:"subagents"`
	Resumable bool       `json:"resumable,omitempty"` // ended, but its conversation can go on
	Usage     Use        `json:"usage"`               // its own and its subagents' together
	Budget    Budget     `json:"budget"`              // with the defaults filled in
	Account   *Account   `json:"account,omitempty"`   // the subscription it runs on, if known
	Context   *Context   `json:"context,omitempty"`   // how full its context window is
	Running   *Running   `json:"running,omitempty"`   // the model it reports using
	Approvals int        `json:"approvals,omitempty"` // its handoffs waiting for the user
	// Waiting lists the roles whose answers it waits for in `tofu team wait`
	// (DESIGN §9.7): shown instead of "working", its state stays the same.
	Waiting []string `json:"waiting,omitempty"`
	// WaitingCmd is set while the agent is waiting for a shell command or tool
	// to finish (not spending model tokens): shown as waiting, like teams.
	WaitingCmd string `json:"waiting_cmd,omitempty"`
	// Background is what it left running when its turn ended, such as a build:
	// it goes on by itself when that is done.
	Background []string `json:"background,omitempty"`
	// QuietSince is set while it works but has shown no sign of it for long:
	// it may be stuck (ADR 0054).
	QuietSince int64 `json:"quiet_since,omitempty"`
	// TurnTokens is the tokens spent in the current turn while working.
	TurnTokens *agent.Tokens `json:"turn_tokens,omitempty"`
	// AvailableCommands lists slash commands/skills advertised live via ACP (ADR 0037).
	AvailableCommands []AgentCommand `json:"available_commands,omitempty"`
}

// AgentCommand is one slash command or skill announced by an ACP agent.
type AgentCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Running is the model and effort an agent's statusline last reported.
type Running struct {
	Model  string `json:"model,omitempty"`  // display name, e.g. "Opus 5.5"
	Effort string `json:"effort,omitempty"` // e.g. "high"
}

// Context is how full a model's context window was at its last call.
type Context struct {
	Used int64 `json:"used"` // tokens the last call read: input and cache
	Size int64 `json:"size"` // the window
	// Guessed: the size wasn't reported, so it is the usual one for the agent.
	Guessed bool `json:"guessed,omitempty"`
}

// Budget is an agent's budget as it applies; 0 = none.
type Budget struct {
	WarnPct     float64 `json:"warn_pct"`
	StopPct     float64 `json:"stop_pct"`
	SubWarnPct  float64 `json:"sub_warn_pct"`
	WeekWarnPct float64 `json:"week_warn_pct"`
	WeekStopPct float64 `json:"week_stop_pct"`
	// AccountStopPct is about the whole account's 5-hour window, not the
	// agent's share of it.
	AccountStopPct float64 `json:"account_stop_pct"`
	// SessionStopPct and AccountWeekStopPct are its session's (SessionLimits).
	SessionStopPct     float64 `json:"session_stop_pct"`
	AccountWeekStopPct float64 `json:"account_week_stop_pct"`
	// StopTokens and StopUSD are its own totals, for providers without quota.
	StopTokens int64   `json:"stop_tokens,omitempty"`
	StopUSD    float64 `json:"stop_usd,omitempty"`
	Custom     bool    `json:"custom,omitempty"` // set for this agent, not the defaults
}

// Account is how much of an agent's subscription windows is used, by anyone.
type Account struct {
	Pool     string  `json:"pool"`
	Used5h   float64 `json:"used_5h"`
	UsedWeek float64 `json:"used_week"`
	// Session5h is what the agent's session used of the 5 hours (an estimate).
	Session5h float64 `json:"session_5h"`
	// ShortMinutes is how long the "5 hours" of this account last when it isn't
	// that: Codex's free plan has a day.
	ShortMinutes int64 `json:"short_minutes,omitempty"`
}

const agentCols = `id, session_id, kind, state, COALESCE(attention,0),
COALESCE(mux_session,''), COALESCE(mux_window,''), COALESCE(mux_pane,''), COALESCE(cwd,''),
COALESCE(agent_session_id,''), COALESCE(transcript_path,''), COALESCE(task,''), COALESCE(worktree,''), COALESCE(branch,''),
warn_pct, stop_pct, sub_warn_pct, week_warn_pct, week_stop_pct, account_stop_pct, stopped, alert, COALESCE(created_at,0), COALESCE(updated_at,0), COALESCE(ended_at,0),
model, effort, role, team_key, COALESCE(runtime,'pty'), COALESCE(mode,''), stop_tokens, stop_usd, cost_usd, cost_conv, needs_brief`

func scanAgent(sc interface{ Scan(...any) error }) (Agent, error) {
	var a Agent
	err := sc.Scan(&a.ID, &a.SessionID, &a.Kind, &a.State, &a.Attention,
		&a.MuxSession, &a.MuxWindow, &a.MuxPane, &a.Cwd, &a.Conversation, &a.Transcript,
		&a.Task, &a.Worktree, &a.Branch, &a.WarnPct, &a.StopPct, &a.SubWarnPct, &a.WeekWarnPct, &a.WeekStopPct, &a.AccountStopPct, &a.Stopped, &a.Alert,
		&a.CreatedAt, &a.UpdatedAt, &a.EndedAt, &a.Model, &a.Effort, &a.Role, &a.TeamKey, &a.Runtime, &a.Mode,
		&a.StopTokens, &a.StopUSD, &a.CostUSD, &a.CostConv, &a.NeedsBrief)
	if a.Runtime == "" {
		a.Runtime = "pty"
	}
	return a, err
}

func (s *Store) InsertAgent(ctx context.Context, a Agent) error {
	rt := a.Runtime
	if rt == "" {
		rt = "pty"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO agents (id, session_id, kind, state, attention, mux_session, mux_window, mux_pane, cwd,
  task, worktree, branch, warn_pct, stop_pct, sub_warn_pct, week_warn_pct, week_stop_pct, account_stop_pct, created_at, updated_at, ended_at, model, effort, role, runtime, mode, stop_tokens, stop_usd)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.SessionID, a.Kind, a.State, a.Attention, a.MuxSession, a.MuxWindow, a.MuxPane, a.Cwd,
		a.Task, a.Worktree, a.Branch, a.WarnPct, a.StopPct, a.SubWarnPct, a.WeekWarnPct, a.WeekStopPct, a.AccountStopPct, a.CreatedAt, a.UpdatedAt, a.EndedAt,
		a.Model, a.Effort, a.Role, rt, a.Mode, a.StopTokens, a.StopUSD)
	return err
}

// UpdateAgent writes the mutable fields of a.
func (s *Store) UpdateAgent(ctx context.Context, a Agent) error {
	rt := a.Runtime
	if rt == "" {
		rt = "pty"
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE agents SET state = ?, attention = ?, mux_session = ?, mux_window = ?, mux_pane = ?,
  agent_session_id = ?, transcript_path = ?, task = NULLIF(?, ''), warn_pct = ?, stop_pct = ?, sub_warn_pct = ?,
  week_warn_pct = ?, week_stop_pct = ?, account_stop_pct = ?,
  stopped = ?, alert = ?, updated_at = ?, ended_at = NULLIF(?, 0), model = ?, effort = ?, role = ?, team_key = ?, runtime = ?, mode = ?,
  stop_tokens = ?, stop_usd = ?, cost_usd = ?, cost_conv = ? WHERE id = ?`,
		a.State, a.Attention, a.MuxSession, a.MuxWindow, a.MuxPane, a.Conversation, a.Transcript,
		a.Task, a.WarnPct, a.StopPct, a.SubWarnPct, a.WeekWarnPct, a.WeekStopPct, a.AccountStopPct, a.Stopped, a.Alert, a.UpdatedAt, a.EndedAt, a.Model, a.Effort, a.Role, a.TeamKey, rt, a.Mode,
		a.StopTokens, a.StopUSD, a.CostUSD, a.CostConv, a.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetNeedsBrief says an agent must be told its role again.
func (s *Store) SetNeedsBrief(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agents SET needs_brief = 1 WHERE id = ?`, id)
	return err
}

// Briefed says an agent was told its role in a conversation. If it has moved
// to another one meanwhile, it still needs to be.
func (s *Store) Briefed(ctx context.Context, id, conversation string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agents SET needs_brief = 0 WHERE id = ? AND COALESCE(agent_session_id, '') = ?`, id, conversation)
	return err
}

func (s *Store) GetAgent(ctx context.Context, id string) (Agent, error) {
	a, err := scanAgent(s.db.QueryRowContext(ctx, `SELECT `+agentCols+` FROM agents WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// LiveAgentByConversation finds the running agent of a kind that has this
// conversation.
func (s *Store) LiveAgentByConversation(ctx context.Context, kind, conversation string) (Agent, error) {
	a, err := scanAgent(s.db.QueryRowContext(ctx, `SELECT `+agentCols+` FROM agents
		WHERE kind = ? AND agent_session_id = ? AND ended_at IS NULL ORDER BY created_at DESC LIMIT 1`, kind, conversation))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (s *Store) queryAgents(ctx context.Context, where string, args ...any) ([]Agent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentCols+` FROM agents WHERE `+where+` ORDER BY created_at, rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAgents returns a session's agents, oldest first.
func (s *Store) ListAgents(ctx context.Context, session string) ([]Agent, error) {
	return s.queryAgents(ctx, `session_id = ?`, session)
}

// ListLiveAgents returns every agent that hasn't ended.
func (s *Store) ListLiveAgents(ctx context.Context) ([]Agent, error) {
	return s.queryAgents(ctx, `ended_at IS NULL`)
}

// FindAgentByMux returns the newest agent that used a multiplexer session name.
func (s *Store) FindAgentByMux(ctx context.Context, name string) (Agent, error) {
	a, err := scanAgent(s.db.QueryRowContext(ctx,
		`SELECT `+agentCols+` FROM agents WHERE mux_session = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}
