package store

import (
	"context"
	"database/sql"
	"errors"
)

// Project sources.
const (
	SourceBuiltin = "builtin"
	SourceConfig  = "config"
	SourceAPI     = "api"
)

type Project struct {
	ID        string `json:"id"` // slug
	Name      string `json:"name"`
	Root      string `json:"root"`
	Source    string `json:"source"`
	VCS       string `json:"vcs"`    // "git" | ""
	Remote    string `json:"remote"` // origin URL without credentials
	CreatedAt int64  `json:"created_at"`
	// Archived projects are put away in the clients' lists; nothing else
	// changes (DESIGN §10.0).
	Archived bool `json:"archived,omitempty"`
}

// UpsertProject inserts p or updates everything except created_at.
func (s *Store) UpsertProject(ctx context.Context, p Project) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO projects (id, name, root, source, vcs, remote, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name = excluded.name, root = excluded.root, source = excluded.source,
  vcs = excluded.vcs, remote = excluded.remote`,
		p.ID, p.Name, p.Root, p.Source, p.VCS, p.Remote, p.CreatedAt)
	return err
}

const projectCols = `id, COALESCE(name,''), root, source, vcs, remote, COALESCE(created_at,0), archived`

func scanProject(sc interface{ Scan(...any) error }) (Project, error) {
	var p Project
	err := sc.Scan(&p.ID, &p.Name, &p.Root, &p.Source, &p.VCS, &p.Remote, &p.CreatedAt, &p.Archived)
	return p, err
}

// SetProjectVCS records what DetectVCS found again.
func (s *Store) SetProjectVCS(ctx context.Context, id, vcs, remote string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET vcs = ?, remote = ? WHERE id = ?`, vcs, remote, id)
	return err
}

// SetProjectArchived archives a project or brings it back.
func (s *Store) SetProjectArchived(ctx context.Context, id string, archived bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET archived = ? WHERE id = ?`, archived, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetProject(ctx context.Context, id string) (Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectCols+` FROM projects ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteProject removes a project and, by cascade, its session history.
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountLiveSessions counts sessions of a project that haven't ended.
func (s *Store) CountLiveSessions(ctx context.Context, project string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE project_id = ? AND ended_at IS NULL`, project).Scan(&n)
	return n, err
}
