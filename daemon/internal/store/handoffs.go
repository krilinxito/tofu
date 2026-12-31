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
	// What it left, kept when it finished (ADR 0054): the agent's context may
	// be cleared right after.
	Reply        string
	Conversation string
	Transcript   string
	Keep         bool
	Verified     string
	VerifiedBy   string
	VerifyNote   string
	MergedAt     int64
}

const handoffCols = `id, session_id, from_agent, by_role, to_agent, role, kind, device,
	remote_session, remote_agent, remote_reply, text, state, reason,
	at, done_at, fresh, worktree, branch, files, tokens, wt_commits, wt_dirty, wt_stat, gate_alerts,
	reply, conversation, transcript, keep, verified, verified_by, verify_note, merged_at`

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
  at, done_at, fresh, worktree, branch, files, tokens, wt_commits, wt_dirty, wt_stat, gate_alerts,
  reply, conversation, transcript, keep, verified, verified_by, verify_note, merged_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  by_role = excluded.by_role, to_agent = excluded.to_agent, role = excluded.role,
  device = excluded.device, remote_session = excluded.remote_session,
  remote_agent = excluded.remote_agent, remote_reply = excluded.remote_reply,
  text = excluded.text, state = excluded.state, reason = excluded.reason,
  done_at = excluded.done_at, fresh = excluded.fresh, worktree = excluded.worktree,
  branch = excluded.branch, files = excluded.files, tokens = excluded.tokens,
  wt_commits = excluded.wt_commits, wt_dirty = excluded.wt_dirty, wt_stat = excluded.wt_stat,
  gate_alerts = excluded.gate_alerts, reply = excluded.reply, conversation = excluded.conversation,
  transcript = excluded.transcript, keep = excluded.keep, verified = excluded.verified,
  verified_by = excluded.verified_by, verify_note = excluded.verify_note, merged_at = excluded.merged_at`,
		h.ID, h.Session, h.From, h.By, h.To, h.Role, h.Kind, h.Device,
		h.RemoteSession, h.RemoteAgent, h.RemoteReply, h.Text, h.State, h.Reason,
		h.At, h.DoneAt, fresh, h.Worktree, h.Branch, filesJSON, h.Tokens,
		h.WTCommits, h.WTDirty, h.WTStat, alertsJSON,
		h.Reply, h.Conversation, h.Transcript, h.Keep, h.Verified, h.VerifiedBy, h.VerifyNote, h.MergedAt,
	)
	return err
}

// ListHandoffs returns persisted handoffs ordered oldest first.
// Empty sessionID returns up to limit most recent handoffs across all sessions.
func (s *Store) ListHandoffs(ctx context.Context, sessionID string, limit int) ([]HandoffRecord, error) {
	if limit <= 0 {
		limit = 500
	}
	if sessionID != "" {
		return s.handoffs(ctx, `SELECT `+handoffCols+` FROM handoffs WHERE session_id = ? ORDER BY at ASC, rowid ASC LIMIT ?`, sessionID, limit)
	}
	return s.handoffs(ctx, `SELECT `+handoffCols+` FROM (SELECT *, rowid FROM handoffs ORDER BY at DESC, rowid DESC LIMIT ?)
		ORDER BY at ASC, rowid ASC`, limit)
}

// HandoffHistory returns a session's handoffs, newest first: all of them, or
// those an agent was given.
func (s *Store) HandoffHistory(ctx context.Context, sessionID, agent string, limit int) ([]HandoffRecord, error) {
	return s.handoffs(ctx, `SELECT `+handoffCols+` FROM handoffs
		WHERE session_id = ? AND (? = '' OR to_agent = ?) ORDER BY at DESC, rowid DESC LIMIT ?`, sessionID, agent, agent, limit)
}

func (s *Store) handoffs(ctx context.Context, query string, args ...any) ([]HandoffRecord, error) {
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
			&h.Reply, &h.Conversation, &h.Transcript, &h.Keep, &h.Verified, &h.VerifiedBy, &h.VerifyNote, &h.MergedAt,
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
