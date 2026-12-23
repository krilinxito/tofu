package store

import (
	"context"
	"encoding/json"
)

// HandoffRecord is a persisted team handoff stored in SQLite so team history,
// files changed, and in-flight handoffs survive daemon restarts (ADR 0028).
type HandoffRecord struct {
	ID            string
	Session       string
	From          string
	By            string
	To            string
	Role          string
	Kind          string
	Device        string
	RemoteSession string
	RemoteAgent   string
	RemoteReply   string
	Text          string
	State         string
	Reason        string
	At            int64
	DoneAt        int64
	Fresh         bool
	Worktree      string
	Branch        string
	Files         []string
	Tokens        int64
	WTCommits     int
	WTDirty       int
	WTStat        string
	GateAlerts    []string
}

func (s *Store) PutHandoff(ctx context.Context, h HandoffRecord) error {
	filesJSON := "[]"
	if len(h.Files) > 0 {
		if b, err := json.Marshal(h.Files); err == nil {
			filesJSON = string(b)
		}
	}
	alertsJSON := "[]"
	if len(h.GateAlerts) > 0 {
		if b, err := json.Marshal(h.GateAlerts); err == nil {
			alertsJSON = string(b)
		}
	}
	fresh := 0
	if h.Fresh {
		fresh = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO handoffs (
  id, session_id, from_agent, by_role, to_agent, role, kind, device,
  remote_session, remote_agent, remote_reply, text, state, reason,
  at, done_at, fresh, worktree, branch, files, tokens, wt_commits, wt_dirty, wt_stat, gate_alerts
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  by_role = excluded.by_role, to_agent = excluded.to_agent, role = excluded.role,
  device = excluded.device, remote_session = excluded.remote_session,
  remote_agent = excluded.remote_agent, remote_reply = excluded.remote_reply,
  text = excluded.text, state = excluded.state, reason = excluded.reason,
  done_at = excluded.done_at, fresh = excluded.fresh, worktree = excluded.worktree,
  branch = excluded.branch, files = excluded.files, tokens = excluded.tokens,
  wt_commits = excluded.wt_commits, wt_dirty = excluded.wt_dirty, wt_stat = excluded.wt_stat,
  gate_alerts = excluded.gate_alerts`,
		h.ID, h.Session, h.From, h.By, h.To, h.Role, h.Kind, h.Device,
		h.RemoteSession, h.RemoteAgent, h.RemoteReply, h.Text, h.State, h.Reason,
		h.At, h.DoneAt, fresh, h.Worktree, h.Branch, filesJSON, h.Tokens,
		h.WTCommits, h.WTDirty, h.WTStat, alertsJSON,
	)
	return err
}

// ListHandoffs returns persisted handoffs ordered oldest first.
// Empty sessionID returns up to limit most recent handoffs across all sessions.
func (s *Store) ListHandoffs(ctx context.Context, sessionID string, limit int) ([]HandoffRecord, error) {
	if limit <= 0 {
		limit = 500
	}
	var query string
	var args []any
	if sessionID != "" {
		query = `SELECT id, session_id, from_agent, by_role, to_agent, role, kind, device,
			remote_session, remote_agent, remote_reply, text, state, reason,
			at, done_at, fresh, worktree, branch, files, tokens, wt_commits, wt_dirty, wt_stat, gate_alerts
			FROM handoffs WHERE session_id = ? ORDER BY at ASC, rowid ASC LIMIT ?`
		args = []any{sessionID, limit}
	} else {
		query = `SELECT id, session_id, from_agent, by_role, to_agent, role, kind, device,
			remote_session, remote_agent, remote_reply, text, state, reason,
			at, done_at, fresh, worktree, branch, files, tokens, wt_commits, wt_dirty, wt_stat, gate_alerts
			FROM (SELECT *, rowid FROM handoffs ORDER BY at DESC, rowid DESC LIMIT ?)
			ORDER BY at ASC, rowid ASC`
		args = []any{limit}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HandoffRecord
	for rows.Next() {
		var h HandoffRecord
		var fresh int
		var filesJSON, alertsJSON string
		if err := rows.Scan(
			&h.ID, &h.Session, &h.From, &h.By, &h.To, &h.Role, &h.Kind, &h.Device,
			&h.RemoteSession, &h.RemoteAgent, &h.RemoteReply, &h.Text, &h.State, &h.Reason,
			&h.At, &h.DoneAt, &fresh, &h.Worktree, &h.Branch, &filesJSON, &h.Tokens,
			&h.WTCommits, &h.WTDirty, &h.WTStat, &alertsJSON,
		); err != nil {
			return nil, err
		}
		h.Fresh = fresh != 0
		if filesJSON != "" && filesJSON != "[]" {
			_ = json.Unmarshal([]byte(filesJSON), &h.Files)
		}
		if alertsJSON != "" && alertsJSON != "[]" {
			_ = json.Unmarshal([]byte(alertsJSON), &h.GateAlerts)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
