package store

import (
	"context"
	"database/sql"
	"time"
)

// Device is a device paired with this daemon (ADR 0019). Only a hash of its
// token is kept.
type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TokenHash string `json:"-"`
	Created   int64  `json:"created"`
	LastUsed  int64  `json:"last_used"`
}

func (s *Store) AddDevice(ctx context.Context, d Device) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO devices (id, name, token_hash, created, last_used) VALUES (?, ?, ?, ?, ?)`,
		d.ID, d.Name, d.TokenHash, d.Created, d.LastUsed)
	return err
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, token_hash, created, last_used FROM devices ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.ID, &d.Name, &d.TokenHash, &d.Created, &d.LastUsed); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RenameDevice returns ErrNotFound if there is no such device.
func (s *Store) RenameDevice(ctx context.Context, id, name string) error {
	return one(s.db.ExecContext(ctx, `UPDATE devices SET name = ? WHERE id = ?`, name, id))
}

func (s *Store) TouchDevice(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET last_used = ? WHERE id = ?`, at.Unix(), id)
	return err
}

// DeleteDevice returns ErrNotFound if there is no such device.
func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	return one(s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id))
}

func one(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}
