package store

import (
	"context"
	"database/sql"
	"errors"
)

// Checkpoint is a hidden git snapshot of an agent's working directory captured
// before a turn, before a rewind (backup), or on demand (ADR 0055).
type Checkpoint struct {
	ID           string `json:"id"`
	SessionID    string `json:"session"`
	AgentID      string `json:"agent"`
	Conversation string `json:"conversation,omitempty"`
	Cwd          string `json:"-"`
	Worktree     string `json:"worktree,omitempty"`
	Ref          string `json:"-"`
	CommitSHA    string `json:"-"`
	TreeSHA      string `json:"tree_sha"`
	HeadSHA      string `json:"head_sha,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
	Kind         string `json:"kind"` // turn | backup | manual
	CreatedAt    int64  `json:"created_at"`
}

func (s *Store) InsertCheckpoint(ctx context.Context, c Checkpoint) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO checkpoints (id, session_id, agent_id, conversation, cwd, worktree, ref, commit_sha, tree_sha, head_sha, prompt, kind, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.SessionID, c.AgentID, c.Conversation, c.Cwd, c.Worktree, c.Ref, c.CommitSHA, c.TreeSHA, c.HeadSHA, c.Prompt, c.Kind, c.CreatedAt)
	return err
}

func (s *Store) GetCheckpoint(ctx context.Context, agentID, id string) (Checkpoint, error) {
	var c Checkpoint
	err := s.db.QueryRowContext(ctx, `
		SELECT id, session_id, agent_id, conversation, cwd, worktree, ref, commit_sha, tree_sha, head_sha, prompt, kind, created_at
		FROM checkpoints WHERE agent_id = ? AND id = ?`, agentID, id).Scan(
		&c.ID, &c.SessionID, &c.AgentID, &c.Conversation, &c.Cwd, &c.Worktree,
		&c.Ref, &c.CommitSHA, &c.TreeSHA, &c.HeadSHA, &c.Prompt, &c.Kind, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) ListCheckpoints(ctx context.Context, agentID string, limit int) ([]Checkpoint, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, agent_id, conversation, cwd, worktree, ref, commit_sha, tree_sha, head_sha, prompt, kind, created_at
		FROM checkpoints WHERE agent_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?`, agentID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanCheckpoints(rows)
}

func (s *Store) ListSessionCheckpoints(ctx context.Context, sessionID string) ([]Checkpoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, agent_id, conversation, cwd, worktree, ref, commit_sha, tree_sha, head_sha, prompt, kind, created_at
		FROM checkpoints WHERE session_id = ? ORDER BY created_at DESC, rowid DESC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanCheckpoints(rows)
}

// BackfillCheckpointConversation fills in the conversation id on checkpoints
// captured before an agent's first hook reported its conversation.
func (s *Store) BackfillCheckpointConversation(ctx context.Context, agentID, conv string) error {
	if conv == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE checkpoints SET conversation = ? WHERE agent_id = ? AND conversation = ''`, conv, agentID)
	return err
}

// TrimCheckpoints removes rows beyond the newest `keep` checkpoints for an
// agent and returns the pruned entries so callers can clean up their git refs.
func (s *Store) TrimCheckpoints(ctx context.Context, agentID string, keep int) ([]Checkpoint, error) {
	if keep <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, agent_id, conversation, cwd, worktree, ref, commit_sha, tree_sha, head_sha, prompt, kind, created_at
		FROM checkpoints WHERE agent_id = ? ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET ?`, agentID, keep)
	if err != nil {
		return nil, err
	}
	pruned, err := scanCheckpoints(rows)
	rows.Close()
	if err != nil || len(pruned) == 0 {
		return pruned, err
	}
	for _, c := range pruned {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM checkpoints WHERE id = ?`, c.ID); err != nil {
			return pruned, err
		}
	}
	return pruned, nil
}

func scanCheckpoints(rows *sql.Rows) ([]Checkpoint, error) {
	out := []Checkpoint{}
	for rows.Next() {
		var c Checkpoint
		if err := rows.Scan(
			&c.ID, &c.SessionID, &c.AgentID, &c.Conversation, &c.Cwd, &c.Worktree,
			&c.Ref, &c.CommitSHA, &c.TreeSHA, &c.HeadSHA, &c.Prompt, &c.Kind, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
