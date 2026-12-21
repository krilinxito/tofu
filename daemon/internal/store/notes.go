package store

import (
	"context"
	"fmt"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// TeamNote is one shared contract, asset path, or decision pinned on a team's
// session board (ADR 0028).
type TeamNote struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	By      string `json:"by"` // role name or "user"
	Text    string `json:"text"`
	At      int64  `json:"at"`
}

func (s *Store) AddTeamNote(ctx context.Context, n TeamNote) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO team_notes (id, session_id, by_role, text, at) VALUES (?, ?, ?, ?, ?)`,
		n.ID, n.Session, n.By, n.Text, n.At)
	return err
}

func (s *Store) ListTeamNotes(ctx context.Context, sessionID string, limit int) ([]TeamNote, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, session_id, by_role, text, at FROM team_notes
WHERE session_id = ? ORDER BY at ASC, rowid ASC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamNote{}
	for rows.Next() {
		var n TeamNote
		if err := rows.Scan(&n.ID, &n.Session, &n.By, &n.Text, &n.At); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) GetTeamNote(ctx context.Context, sessionID, id string) (TeamNote, error) {
	var n TeamNote
	err := s.db.QueryRowContext(ctx, `
SELECT id, session_id, by_role, text, at FROM team_notes WHERE session_id = ? AND id = ?`, sessionID, id).
		Scan(&n.ID, &n.Session, &n.By, &n.Text, &n.At)
	if err != nil {
		return n, fmt.Errorf("%w: no note %s", errs.NotFound, id)
	}
	return n, nil
}

func (s *Store) DeleteTeamNote(ctx context.Context, sessionID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM team_notes WHERE session_id = ? AND id = ?`, sessionID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: no note %s", errs.NotFound, id)
	}
	return nil
}
