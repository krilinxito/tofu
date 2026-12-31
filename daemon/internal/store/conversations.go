package store

import (
	"context"
	"database/sql"
	"errors"
)

// Conversation is one an agent had. Clearing its context starts another; the
// database keeps the list by itself (a trigger on agents, ADR 0054).
type Conversation struct {
	ID         string `json:"id"`
	StartedAt  int64  `json:"started_at"`
	Title      string `json:"title,omitempty"` // how the first message starts
	Transcript string `json:"-"`
}

// Conversations lists what an agent talked about, newest first.
func (s *Store) Conversations(ctx context.Context, agent string, limit int) ([]Conversation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, started_at, title, transcript FROM conversations
		WHERE agent_id = ? ORDER BY started_at DESC, rowid DESC LIMIT ?`, agent, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.StartedAt, &c.Title, &c.Transcript); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConversationOf finds one conversation of an agent.
func (s *Store) ConversationOf(ctx context.Context, agent, id string) (Conversation, error) {
	var c Conversation
	err := s.db.QueryRowContext(ctx, `SELECT id, started_at, title, transcript FROM conversations WHERE agent_id = ? AND id = ?`, agent, id).
		Scan(&c.ID, &c.StartedAt, &c.Title, &c.Transcript)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// TitleConversation keeps a conversation's title.
func (s *Store) TitleConversation(ctx context.Context, agent, id, title string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET title = ? WHERE agent_id = ? AND id = ?`, title, agent, id)
	return err
}
