package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Session is one piece of work (a "chat") holding one or more agents.
type Session struct {
	ID        string `json:"id"`
	ProjectID string `json:"project"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	EndedAt   int64  `json:"ended_at,omitempty"`
	Team      *Team  `json:"team,omitempty"` // nil: no team (DESIGN §9.7)
}

// Team is a session in "orchestra" mode (DESIGN §9.7): an org chart of
// roles. The orchestrator starts with the session; the other roles start
// when the orchestrator hands them a task, up to Max agents each.
type Team struct {
	Members []Member `json:"members"`
	// ClaudeAuto lets handoffs reach Claude agents without the user's
	// approval (ADR 0024). Off by default.
	ClaudeAuto bool `json:"claude_auto,omitempty"`
}

// Orchestrator is the role that leads a team.
const Orchestrator = "orchestrator"

// Member is one role in a team and how to start its agents.
type Member struct {
	Role   string `json:"role"` // "orchestrator", "reviewer", or the user's own ("frontend")
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Mode   string `json:"mode,omitempty"` // agy's --mode: accept-edits | auto | plan; "" asks
	Max    int    `json:"max,omitempty"`  // agents of this role at once; 0 = 1
	Note   string `json:"note,omitempty"` // what the role is for, told to the orchestrator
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

const sessionCols = `id, project_id, COALESCE(title,''), COALESCE(created_at,0), COALESCE(updated_at,0), COALESCE(ended_at,0), team`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	var team string
	err := sc.Scan(&x.ID, &x.ProjectID, &x.Title, &x.CreatedAt, &x.UpdatedAt, &x.EndedAt, &team)
	if err == nil && team != "" {
		var t Team
		if json.Unmarshal([]byte(team), &t) == nil {
			x.Team = &t
		}
	}
	return x, err
}

func (s *Store) InsertSession(ctx context.Context, x Session) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO sessions (id, project_id, title, created_at, updated_at, ended_at, team) VALUES (?, ?, ?, ?, ?, NULLIF(?, 0), ?)`,
		x.ID, x.ProjectID, x.Title, x.CreatedAt, x.UpdatedAt, x.EndedAt, teamJSON(x.Team))
	return err
}

func (s *Store) UpdateSession(ctx context.Context, x Session) error {
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET title = ?, updated_at = ?, ended_at = NULLIF(?, 0), team = ? WHERE id = ?`,
		x.Title, x.UpdatedAt, x.EndedAt, teamJSON(x.Team), x.ID)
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
