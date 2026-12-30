package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// FactoryConfig holds explicit overnight/autonomous mode settings for a session
// (ADR 0031): quiet notifications, verification command, and Sleep Safe caps.
type FactoryConfig struct {
	Enabled      bool    `json:"enabled"`
	VerifyCmd    string  `json:"verify_cmd,omitempty"`
	MaxAttempts  int     `json:"max_attempts,omitempty"`
	QuietNight   bool    `json:"quiet_night,omitempty"`
	ClaudeCapPct float64 `json:"claude_cap_pct,omitempty"`
	AgyCapPct    float64 `json:"agy_cap_pct,omitempty"`
	Branch       string  `json:"branch,omitempty"`
}

// Session is one piece of work (a "chat") holding one or more agents.
type Session struct {
	ID           string         `json:"id"`
	ProjectID    string         `json:"project"`
	Title        string         `json:"title"`
	CreatedAt    int64          `json:"created_at"`
	UpdatedAt    int64          `json:"updated_at"`
	EndedAt      int64          `json:"ended_at,omitempty"`
	Pinned       bool           `json:"pinned,omitempty"`
	SnoozedUntil int64          `json:"snoozed_until,omitempty"`
	Settled      bool           `json:"settled,omitempty"`
	Team         *Team          `json:"team,omitempty"`    // nil: no team (DESIGN §9.7)
	Factory      *FactoryConfig `json:"factory,omitempty"` // nil: normal Co-Pilot mode (ADR 0031)
	Limits       *SessionLimits `json:"limits,omitempty"`  // nil: none of its own (ADR 0048)
}

// SessionLimits stop a session's agents together, in percent of a
// subscription window (ADR 0048).
type SessionLimits struct {
	// SessionStopPct: what its agents may use of 5 hours, added up. Each
	// subscription (Claude, Antigravity) counts on its own.
	SessionStopPct float64 `json:"session_stop_pct,omitempty"`
	// AccountWeekStopPct: stop once the whole account used this much of the
	// week, whoever used it. nil: the device's default; 0: off.
	AccountWeekStopPct *float64 `json:"account_week_stop_pct,omitempty"`
}

// Team is a session in "orchestra" mode (DESIGN §9.7): an org chart of
// roles. The orchestrator starts with the session; the other roles start
// when their lead hands them a task, up to Max agents each. A role reports
// to the orchestrator or to another role (ADR 0025).
type Team struct {
	Members []Member `json:"members"`
	// ClaudeAuto lets handoffs reach Claude agents without the user's
	// approval (ADR 0024). Off by default.
	ClaudeAuto bool `json:"claude_auto,omitempty"`
	// PlanFirst: the orchestrator settles the architecture with the user
	// before it hands out work (its brief says so; Tofu enforces nothing).
	PlanFirst bool `json:"plan_first,omitempty"`
	// Blueprint names the saved blueprint the team came from, if any.
	Blueprint string `json:"blueprint,omitempty"`
	// Temporary marks a blueprint activated mid-session by an agent (ADR 0029),
	// which can be disbanded to return the session to solo mode.
	Temporary bool `json:"temporary,omitempty"`
	// Paused holds team orchestration (soft pause) so the user can talk to
	// workers directly without the orchestrator or leads interrupting.
	Paused bool `json:"paused,omitempty"`
	// MaxReviewLoops caps consecutive automated review/bounce rounds before
	// holding the next handoff in HandApproval with reason "review_cap" (ADR 0039).
	// Nil = DefaultMaxReviewLoops (3); 0 = unlimited; 1..10 = explicit cap.
	MaxReviewLoops *int `json:"max_review_loops,omitempty"`
}

// DefaultMaxReviewLoops is the default multi-model review loop cap when unset.
const DefaultMaxReviewLoops = 3

// EffectiveMaxReviewLoops returns the configured cap (0 = unlimited, default 3).
func (t *Team) EffectiveMaxReviewLoops() int {
	if t == nil || t.MaxReviewLoops == nil {
		return DefaultMaxReviewLoops
	}
	if *t.MaxReviewLoops < 0 {
		return 0
	}
	return *t.MaxReviewLoops
}

// Orchestrator is the role that leads a team.
const Orchestrator = "orchestrator"

// RoleFallback defines a per-role backup agent target (ADR 0035).
type RoleFallback struct {
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Mode   string `json:"mode,omitempty"`
}

// Member is one role in a team and how to start its agents.
type Member struct {
	Role   string `json:"role"` // "orchestrator", "reviewer", or the user's own ("frontend")
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Mode   string `json:"mode,omitempty"` // agy's --mode: accept-edits | auto | plan; "" asks
	Max    int    `json:"max,omitempty"`  // agents of this role at once; 0 = 1
	Note   string `json:"note,omitempty"` // what the role is for, told to its lead
	// Device is an optional target device name or tag (e.g. "pc", "gpu");
	// empty means the local daemon.
	Device string `json:"device,omitempty"`
	// ReportsTo is the role that hands this one its tasks; "" = the
	// orchestrator. Never set on the orchestrator.
	ReportsTo string `json:"reports_to,omitempty"`
	// Context is the user's instructions for this role (the project, how
	// to work); Subagents says it may start subagents of its own. Both go
	// into Brief, which the client builds from them and shows.
	Context   string `json:"context,omitempty"`
	Subagents bool   `json:"subagents,omitempty"`
	// Worktree gives each new agent of this role its own git worktree and
	// branch so parallel workers do not collide (ADR 0028).
	Worktree bool `json:"worktree,omitempty"`
	// Owns lists the folders or file globs this role is responsible for
	// (e.g. "models/, assets/"), shown in the graph, `tofu team`, and briefs.
	Owns string `json:"owns,omitempty"`
	// Fresh automatically clears an idle agent of this role (/clear) before
	// handing it a new task when its lead invokes `tofu team ask`.
	Fresh bool `json:"fresh,omitempty"`
	// Skills lists existing skill slugs linked to this role (e.g. ["anti-slop"]).
	Skills []string `json:"skills,omitempty"`
	// NativeAgent syncs a project-local agent file (.claude/agents/tofu-<role>.md,
	// .agents/agents/tofu-<role>.md, or .opencode/agents/tofu-<role>.md) and starts
	// claude/agy with `--agent tofu-<role>` so role instructions survive /clear (ADR 0036).
	NativeAgent bool `json:"native_agent,omitempty"`
	// WarnPct, StopPct, WeekWarnPct and WeekStopPct set per-agent budgets for agents of this
	// role (0 or nil = inherit device default).
	WarnPct     *float64 `json:"warn_pct,omitempty"`
	StopPct     *float64 `json:"stop_pct,omitempty"`
	WeekWarnPct *float64 `json:"week_warn_pct,omitempty"`
	WeekStopPct *float64 `json:"week_stop_pct,omitempty"`
	// Fallback optionally overrides global fallback chains for this role (ADR 0035).
	Fallback []RoleFallback `json:"fallback,omitempty"`
	// Brief is what a new agent of this role is told before its first
	// task, in the same message (the orchestrator's is the session's task).
	Brief string `json:"brief,omitempty"`
	// X and Y place the role in the editor's graph; layout only.
	X float64 `json:"x,omitempty"`
	Y float64 `json:"y,omitempty"`
}

// Lead is the role that hands this one its tasks ("" for the orchestrator).
func (m Member) Lead() string {
	switch {
	case m.Role == Orchestrator:
		return ""
	case m.ReportsTo == "":
		return Orchestrator
	}
	return m.ReportsTo
}

// Reports lists the roles whose lead is role.
func (t *Team) Reports(role string) []Member {
	var out []Member
	for _, m := range t.Members {
		if m.Lead() == role {
			out = append(out, m)
		}
	}
	return out
}

// Member returns the member with a role.
func (t *Team) Member(role string) (Member, bool) {
	for _, m := range t.Members {
		if m.Role == role {
			return m, true
		}
	}
	return Member{}, false
}

const sessionCols = `id, project_id, COALESCE(title,''), COALESCE(created_at,0), COALESCE(updated_at,0), COALESCE(ended_at,0), COALESCE(pinned,0), COALESCE(snoozed_until,0), COALESCE(settled,0), team, factory, limits`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	var pinned, settled int
	var team, factory, limits string
	err := sc.Scan(&x.ID, &x.ProjectID, &x.Title, &x.CreatedAt, &x.UpdatedAt, &x.EndedAt, &pinned, &x.SnoozedUntil, &settled, &team, &factory, &limits)
	x.Pinned = pinned != 0
	x.Settled = settled != 0
	if err == nil && team != "" {
		var t Team
		if json.Unmarshal([]byte(team), &t) == nil {
			x.Team = &t
		}
	}
	if err == nil && factory != "" {
		var f FactoryConfig
		if json.Unmarshal([]byte(factory), &f) == nil && f.Enabled {
			x.Factory = &f
		}
	}
	if err == nil && limits != "" {
		var l SessionLimits
		if json.Unmarshal([]byte(limits), &l) == nil {
			x.Limits = &l
		}
	}
	return x, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) InsertSession(ctx context.Context, x Session) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO sessions (id, project_id, title, created_at, updated_at, ended_at, pinned, snoozed_until, settled, team, factory, limits) VALUES (?, ?, ?, ?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, ?)`,
		x.ID, x.ProjectID, x.Title, x.CreatedAt, x.UpdatedAt, x.EndedAt, boolInt(x.Pinned), x.SnoozedUntil, boolInt(x.Settled), teamJSON(x.Team), factoryJSON(x.Factory), limitsJSON(x.Limits))
	return err
}

func (s *Store) UpdateSession(ctx context.Context, x Session) error {
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET title = ?, updated_at = ?, ended_at = NULLIF(?, 0), pinned = ?, snoozed_until = ?, settled = ?, team = ?, factory = ?, limits = ? WHERE id = ?`,
		x.Title, x.UpdatedAt, x.EndedAt, boolInt(x.Pinned), x.SnoozedUntil, boolInt(x.Settled), teamJSON(x.Team), factoryJSON(x.Factory), limitsJSON(x.Limits), x.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	x, err := scanSession(s.db.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// ListSessions returns sessions newest first. Empty project = all.
func (s *Store) ListSessions(ctx context.Context, project string, includeEnded bool) ([]Session, error) {
	q := `SELECT ` + sessionCols + ` FROM sessions WHERE (? = '' OR project_id = ?)`
	if !includeEnded {
		q += ` AND ended_at IS NULL`
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY created_at DESC, rowid DESC`, project, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// DeleteSession removes a session and, by cascade, its agents and subagents.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE agent_id IN (SELECT id FROM agents WHERE session_id = ?)`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// PruneSessions deletes sessions that ended before the given unix time and
// returns how many were removed.
func (s *Store) PruneSessions(ctx context.Context, endedBefore int64) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM sessions WHERE ended_at IS NOT NULL AND ended_at < ?`, endedBefore)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.DeleteSession(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
			return 0, err
		}
	}
	return len(ids), nil
}

func teamJSON(t *Team) string {
	if t == nil {
		return ""
	}
	b, _ := json.Marshal(t)
	return string(b)
}

func limitsJSON(l *SessionLimits) string {
	if l == nil || *l == (SessionLimits{}) {
		return ""
	}
	b, _ := json.Marshal(l)
	return string(b)
}

func factoryJSON(f *FactoryConfig) string {
	if f == nil || !f.Enabled {
		return ""
	}
	b, _ := json.Marshal(f)
	return string(b)
}
