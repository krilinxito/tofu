package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Blueprint is a saved team architecture (ADR 0025): its roles, how they
// report to each other and their instructions. No goal and no project: it
// is reused across sessions. Source says where it lives: "device" (this
// daemon's database) or "project" (.tofu/blueprints in a project).
type Blueprint struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Team      Team   `json:"team"`
	Source    string `json:"source"`
	CreatedAt int64  `json:"created_at,omitempty"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
}

func scanBlueprint(sc interface{ Scan(...any) error }) (Blueprint, error) {
	var b Blueprint
	var team string
	err := sc.Scan(&b.ID, &b.Name, &team, &b.CreatedAt, &b.UpdatedAt)
	if err == nil {
		err = json.Unmarshal([]byte(team), &b.Team)
	}
	b.Source = "device"
	return b, err
}

// ListBlueprints returns this device's blueprints by name.
func (s *Store) ListBlueprints(ctx context.Context) ([]Blueprint, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, team, created_at, updated_at FROM blueprints ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Blueprint{}
	for rows.Next() {
		b, err := scanBlueprint(rows)
		if err != nil {
			continue // one that doesn't read is skipped, not fatal
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) GetBlueprint(ctx context.Context, id string) (Blueprint, error) {
	b, err := scanBlueprint(s.db.QueryRowContext(ctx, `SELECT id, name, team, created_at, updated_at FROM blueprints WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	return b, err
}

// PutBlueprint inserts or replaces a blueprint.
func (s *Store) PutBlueprint(ctx context.Context, b Blueprint) error {
	team, err := json.Marshal(b.Team)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO blueprints (id, name, team, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name = excluded.name, team = excluded.team, updated_at = excluded.updated_at`,
		b.ID, b.Name, string(team), b.CreatedAt, b.UpdatedAt)
	return err
}

func (s *Store) DeleteBlueprint(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM blueprints WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
