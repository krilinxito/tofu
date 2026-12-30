package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// Use is what an agent or a subagent used: tokens, and its estimated share
// of the subscription windows in percentage points (DESIGN §18).
type Use struct {
	Tokens    agent.Tokens `json:"tokens"`
	Share5h   float64      `json:"share_5h"`
	ShareWeek float64      `json:"share_week"`
}

func (u Use) Add(o Use) Use {
	return Use{u.Tokens.Add(o.Tokens), u.Share5h + o.Share5h, u.ShareWeek + o.ShareWeek}
}

// Usage is the stored usage of an agent (Owner "") or one of its subagents,
// with how far its transcript has been read.
type Usage struct {
	AgentID string
	Owner   string
	Path    string
	ReadTo  int64
	LastID  string
	Last    agent.Tokens
	Use
	Warned bool // its subagent warning was given
}

const usageCols = `agent_id, owner, path, read_to, last_id, last, input_tokens, output_tokens, cache_read_tokens,
cache_write_tokens, share_5h, share_week, warned`

// AgentUsage returns the rows of an agent, its own first.
func (s *Store) AgentUsage(ctx context.Context, agentID string) ([]Usage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+usageCols+` FROM usage WHERE agent_id = ? ORDER BY owner`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Usage
	for rows.Next() {
		var u Usage
		var last string
		if err := rows.Scan(&u.AgentID, &u.Owner, &u.Path, &u.ReadTo, &u.LastID, &last,
			&u.Tokens.Input, &u.Tokens.Output, &u.Tokens.CacheRead, &u.Tokens.CacheWrite,
			&u.Share5h, &u.ShareWeek, &u.Warned); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(last), &u.Last)
		out = append(out, u)
	}
	return out, rows.Err()
}

// PutUsage inserts or replaces a row.
func (s *Store) PutUsage(ctx context.Context, u Usage) error {
	last, _ := json.Marshal(u.Last)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO usage (`+usageCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (agent_id, owner) DO UPDATE SET path = excluded.path, read_to = excluded.read_to,
  last_id = excluded.last_id, last = excluded.last, input_tokens = excluded.input_tokens,
  output_tokens = excluded.output_tokens, cache_read_tokens = excluded.cache_read_tokens,
  cache_write_tokens = excluded.cache_write_tokens, share_5h = excluded.share_5h,
  share_week = excluded.share_week, warned = excluded.warned`,
		u.AgentID, u.Owner, u.Path, u.ReadTo, u.LastID, string(last),
		u.Tokens.Input, u.Tokens.Output, u.Tokens.CacheRead, u.Tokens.CacheWrite, u.Share5h, u.ShareWeek, u.Warned)
	return err
}

// QuotaReading is a stored reading of a subscription window.
type QuotaReading struct {
	agent.Quota
	At int64 `json:"at"`
	// ReadAt is when the provider last said it (0 = never). A window that was
	// renewed since is set to 0 by Tofu, which makes At newer than ReadAt.
	ReadAt int64 `json:"read_at"`
}

// AddQuota stores a reading.
func (s *Store) AddQuota(ctx context.Context, q agent.Quota, at int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO account_quota (pool, bucket, ts, used_pct, resets_at) VALUES (?, ?, ?, ?, ?)`,
		q.Pool, q.Window, at, q.Used, q.Resets)
	return err
}

// QuotaRead notes that the provider said a window's use at that time, whether
// or not it changed.
func (s *Store) QuotaRead(ctx context.Context, q agent.Quota, at int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO quota_read (pool, bucket, at, minutes) VALUES (?, ?, ?, ?)
ON CONFLICT (pool, bucket) DO UPDATE SET at = MAX(at, excluded.at), minutes = excluded.minutes`, q.Pool, q.Window, at, q.Minutes)
	return err
}

// LatestQuota returns the newest reading of each window.
func (s *Store) LatestQuota(ctx context.Context) ([]QuotaReading, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT q.pool, q.bucket, q.ts, q.used_pct, COALESCE(q.resets_at, 0), COALESCE(x.at, 0), COALESCE(x.minutes, 0)
FROM account_quota q LEFT JOIN quota_read x ON x.pool = q.pool AND x.bucket = q.bucket
WHERE q.rowid = (SELECT rowid FROM account_quota WHERE pool = q.pool AND bucket = q.bucket ORDER BY ts DESC, rowid DESC LIMIT 1)
ORDER BY q.pool, q.bucket`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QuotaReading
	for rows.Next() {
		var q QuotaReading
		if err := rows.Scan(&q.Pool, &q.Window, &q.At, &q.Used, &q.Resets, &q.ReadAt, &q.Minutes); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// PruneQuota deletes readings older than cutoff, keeping each window's newest.
func (s *Store) PruneQuota(ctx context.Context, cutoff int64) error {
	_, err := s.db.ExecContext(ctx, `
DELETE FROM account_quota WHERE ts < ? AND rowid NOT IN (
  SELECT (SELECT rowid FROM account_quota WHERE pool = q.pool AND bucket = q.bucket ORDER BY ts DESC, rowid DESC LIMIT 1)
  FROM (SELECT DISTINCT pool, bucket FROM account_quota) q)`, cutoff)
	return err
}

// AgentShare is what one agent and its subagents used of the windows.
type AgentShare struct {
	AgentID, Kind, Model string
	EndedAt              int64 // 0 = running
	Share5h, ShareWeek   float64
}

// Shares lists what running agents, and those that ended since then, used.
func (s *Store) Shares(ctx context.Context, endedSince int64) ([]AgentShare, error) {
	return s.shares(ctx, "", endedSince)
}

// SessionShares is Shares for one session.
func (s *Store) SessionShares(ctx context.Context, session string, endedSince int64) ([]AgentShare, error) {
	return s.shares(ctx, session, endedSince)
}

func (s *Store) shares(ctx context.Context, session string, endedSince int64) ([]AgentShare, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT a.id, a.kind, a.model, COALESCE(a.ended_at, 0), SUM(u.share_5h), SUM(u.share_week)
FROM agents a JOIN usage u ON u.agent_id = a.id
WHERE (? = '' OR a.session_id = ?) AND (COALESCE(a.ended_at, 0) = 0 OR a.ended_at >= ?) GROUP BY a.id`, session, session, endedSince)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentShare
	for rows.Next() {
		var x AgentShare
		if err := rows.Scan(&x.AgentID, &x.Kind, &x.Model, &x.EndedAt, &x.Share5h, &x.ShareWeek); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// PastTask is an agent that has ended, with what it used.
type PastTask struct {
	AgentID string `json:"agent"`
	Session string `json:"session"`
	Project string `json:"project"`
	Kind    string `json:"kind"`
	Task    string `json:"task"` // what it was given, or the session's title
	Started int64  `json:"started_at"`
	Ended   int64  `json:"ended_at"`
	Subs    int    `json:"subagents"`
	Stopped bool   `json:"stopped,omitempty"`
	Use
}

// PastTasks returns the agents of a project ("" = all) that ended after
// `since` and used something, newest first.
func (s *Store) PastTasks(ctx context.Context, project string, since int64, limit int) ([]PastTask, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT a.id, a.session_id, x.project_id, a.kind, COALESCE(NULLIF(a.task, ''), x.title, ''), COALESCE(a.created_at, 0), a.ended_at,
  a.stopped, (SELECT COUNT(*) FROM usage v WHERE v.agent_id = a.id AND v.owner != ''),
  SUM(u.input_tokens), SUM(u.output_tokens), SUM(u.cache_read_tokens), SUM(u.cache_write_tokens),
  SUM(u.share_5h), SUM(u.share_week)
FROM agents a JOIN sessions x ON x.id = a.session_id JOIN usage u ON u.agent_id = a.id
WHERE (?1 = '' OR x.project_id = ?1) AND a.ended_at IS NOT NULL AND a.ended_at >= ?2
GROUP BY a.id HAVING SUM(u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens) > 0
ORDER BY a.ended_at DESC LIMIT ?3`, project, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PastTask{}
	for rows.Next() {
		var p PastTask
		var ended sql.NullInt64
		if err := rows.Scan(&p.AgentID, &p.Session, &p.Project, &p.Kind, &p.Task, &p.Started, &ended, &p.Stopped, &p.Subs,
			&p.Tokens.Input, &p.Tokens.Output, &p.Tokens.CacheRead, &p.Tokens.CacheWrite, &p.Share5h, &p.ShareWeek); err != nil {
			return nil, err
		}
		p.Ended = ended.Int64
		out = append(out, p)
	}
	return out, rows.Err()
}

// AuditAgentRow is one agent's aggregated usage within an audit window (ADR 0039).
type AuditAgentRow struct {
	AgentID   string
	SessionID string
	ProjectID string
	Title     string
	Kind      string
	Model     string
	Effort    string
	Role      string
	Task      string
	CreatedAt int64
	EndedAt   int64
	Stopped   bool
	Use
}

// AuditHandoffRow is a team handoff row joined with its session's project & title.
type AuditHandoffRow struct {
	ID         string
	SessionID  string
	ProjectID  string
	Title      string
	ByRole     string
	ToAgent    string
	Role       string
	Kind       string
	State      string
	Reason     string
	At         int64
	DoneAt     int64
	Files      []string
	Tokens     int64
	GateAlerts []string
}

// AuditData returns agent usage rows and team handoffs since `since` (unix seconds)
// for the given project ("" = all) so the deterministic efficiency audit can
// compute model burn, over-provisioning, and loop hotspots at 0 tokens.
func (s *Store) AuditData(ctx context.Context, project string, since int64) ([]AuditAgentRow, []AuditHandoffRow, error) {
	arows, err := s.db.QueryContext(ctx, `
SELECT a.id, a.session_id, x.project_id, COALESCE(NULLIF(x.title, ''), a.task, ''),
  a.kind, COALESCE(a.model, ''), COALESCE(a.effort, ''), COALESCE(a.role, ''), COALESCE(a.task, ''),
  COALESCE(a.created_at, 0), COALESCE(a.ended_at, 0), a.stopped,
  COALESCE(SUM(u.input_tokens), 0), COALESCE(SUM(u.output_tokens), 0),
  COALESCE(SUM(u.cache_read_tokens), 0), COALESCE(SUM(u.cache_write_tokens), 0),
  COALESCE(SUM(u.share_5h), 0), COALESCE(SUM(u.share_week), 0)
FROM agents a
JOIN sessions x ON x.id = a.session_id
LEFT JOIN usage u ON u.agent_id = a.id
WHERE (?1 = '' OR x.project_id = ?1)
  AND COALESCE(a.ended_at, a.updated_at, a.created_at, 0) >= ?2
  AND a.kind != 'shell'
GROUP BY a.id
ORDER BY COALESCE(a.ended_at, a.updated_at, a.created_at, 0) DESC`, project, since)
	if err != nil {
		return nil, nil, err
	}
	defer arows.Close()
	var agents []AuditAgentRow
	for arows.Next() {
		var r AuditAgentRow
		if err := arows.Scan(
			&r.AgentID, &r.SessionID, &r.ProjectID, &r.Title,
			&r.Kind, &r.Model, &r.Effort, &r.Role, &r.Task,
			&r.CreatedAt, &r.EndedAt, &r.Stopped,
			&r.Tokens.Input, &r.Tokens.Output, &r.Tokens.CacheRead, &r.Tokens.CacheWrite,
			&r.Share5h, &r.ShareWeek,
		); err != nil {
			return nil, nil, err
		}
		agents = append(agents, r)
	}
	if err := arows.Err(); err != nil {
		return nil, nil, err
	}

	hrows, err := s.db.QueryContext(ctx, `
SELECT h.id, h.session_id, x.project_id, COALESCE(x.title, ''),
  h.by_role, h.to_agent, h.role, h.kind, h.state, h.reason,
  h.at, h.done_at, h.files, h.tokens, h.gate_alerts
FROM handoffs h
JOIN sessions x ON x.id = h.session_id
WHERE (?1 = '' OR x.project_id = ?1) AND h.at >= ?2
ORDER BY h.at ASC`, project, since)
	if err != nil {
		return nil, nil, err
	}
	defer hrows.Close()
	var handoffs []AuditHandoffRow
	for hrows.Next() {
		var h AuditHandoffRow
		var filesJSON, alertsJSON string
		if err := hrows.Scan(
			&h.ID, &h.SessionID, &h.ProjectID, &h.Title,
			&h.ByRole, &h.ToAgent, &h.Role, &h.Kind, &h.State, &h.Reason,
			&h.At, &h.DoneAt, &filesJSON, &h.Tokens, &alertsJSON,
		); err != nil {
			return nil, nil, err
		}
		if filesJSON != "" && filesJSON != "[]" {
			_ = json.Unmarshal([]byte(filesJSON), &h.Files)
		}
		if alertsJSON != "" && alertsJSON != "[]" {
			_ = json.Unmarshal([]byte(alertsJSON), &h.GateAlerts)
		}
		handoffs = append(handoffs, h)
	}
	return agents, handoffs, hrows.Err()
}
