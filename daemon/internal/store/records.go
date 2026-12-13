package store

import (
	"context"
	"database/sql"
	"errors"
)

type Project struct {
	ID        string `json:"id"` // = slug
	Name      string `json:"name"`
	Root      string `json:"root"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) UpsertProject(ctx context.Context, p Project) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO projects (id, name, root, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name = excluded.name, root = excluded.root`,
		p.ID, p.Name, p.Root, p.CreatedAt)
	return err
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(name,''), root, COALESCE(created_at,0) FROM projects ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Root, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Session is a row of the sessions table. Limits, worktree and agent
// linkage are stored but only used from later phases.
type Session struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project"`
	Agent      string `json:"agent"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Attention  bool   `json:"attention"`
	MuxSession string `json:"mux_session"`
	MuxWindow  string `json:"mux_window"`
	MuxPane    string `json:"mux_pane"`
	Cwd        string `json:"cwd"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	EndedAt    int64  `json:"ended_at,omitempty"`
}

const sessionCols = `id, COALESCE(project_id,''), agent, COALESCE(title,''), state, COALESCE(attention,0),
COALESCE(mux_session,''), COALESCE(mux_window,''), COALESCE(mux_pane,''), COALESCE(cwd,''),
COALESCE(created_at,0), COALESCE(updated_at,0), COALESCE(ended_at,0)`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	err := sc.Scan(&x.ID, &x.ProjectID, &x.Agent, &x.Title, &x.State, &x.Attention,
		&x.MuxSession, &x.MuxWindow, &x.MuxPane, &x.Cwd, &x.CreatedAt, &x.UpdatedAt, &x.EndedAt)
	return x, err
}

func (s *Store) InsertSession(ctx context.Context, x Session) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO sessions (id, project_id, agent, title, state, attention, mux_session, mux_window, mux_pane, cwd, created_at, updated_at, ended_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, 0))`,
		x.ID, x.ProjectID, x.Agent, x.Title, x.State, x.Attention, x.MuxSession, x.MuxWindow, x.MuxPane, x.Cwd,
		x.CreatedAt, x.UpdatedAt, x.EndedAt)
	return err
}

// UpdateSession writes the mutable fields of x.
func (s *Store) UpdateSession(ctx context.Context, x Session) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE sessions SET title = ?, state = ?, attention = ?, mux_session = ?, mux_window = ?, mux_pane = ?,
  updated_at = ?, ended_at = NULLIF(?, 0) WHERE id = ?`,
		x.Title, x.State, x.Attention, x.MuxSession, x.MuxWindow, x.MuxPane, x.UpdatedAt, x.EndedAt, x.ID)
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
		return Session{}, ErrNotFound
	}
	return x, err
}

// FindByMuxSession returns the newest session that used a multiplexer session name.
func (s *Store) FindByMuxSession(ctx context.Context, name string) (Session, error) {
	x, err := scanSession(s.db.QueryRowContext(ctx,
		`SELECT `+sessionCols+` FROM sessions WHERE mux_session = ? ORDER BY created_at DESC LIMIT 1`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	return x, err
}

// ListSessions returns sessions newest first. Empty project = all.
func (s *Store) ListSessions(ctx context.Context, project string, includeEnded bool) ([]Session, error) {
	q := `SELECT ` + sessionCols + ` FROM sessions WHERE (? = '' OR project_id = ?)`
	if !includeEnded {
		q += ` AND ended_at IS NULL`
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY created_at DESC, id DESC`, project, project)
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
