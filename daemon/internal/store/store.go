// Package store persists projects and sessions in SQLite (DESIGN §10.2).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("store: not found")

type Store struct{ db *sql.DB }

// Open opens (creating if needed) the database at path and migrates it.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; keeps SQLite simple and serialised
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// migrations are append-only; index i brings the schema to user_version i+1.
var migrations = []string{`
CREATE TABLE projects (id TEXT PRIMARY KEY, name TEXT, root TEXT NOT NULL, created_at INTEGER);
CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  project_id TEXT REFERENCES projects(id),
  agent TEXT NOT NULL,
  title TEXT, state TEXT NOT NULL, attention INTEGER DEFAULT 0,
  mux_session TEXT, mux_window TEXT, mux_pane TEXT,
  agent_session_id TEXT,
  transcript_path TEXT, cwd TEXT, worktree TEXT, branch TEXT,
  soft_limit_usd REAL, hard_limit_usd REAL,
  created_at INTEGER, updated_at INTEGER, ended_at INTEGER
);
CREATE INDEX sessions_project ON sessions(project_id);
CREATE INDEX sessions_mux ON sessions(mux_session);
CREATE TABLE events (id INTEGER PRIMARY KEY, session_id TEXT, ts INTEGER, kind TEXT, payload TEXT);
CREATE TABLE usage_samples (
  session_id TEXT, ts INTEGER, cost_usd REAL, cost_estimated INTEGER,
  input_tokens INTEGER, output_tokens INTEGER, ctx_used_pct REAL, model TEXT
);
CREATE TABLE account_quota (agent TEXT, bucket TEXT, ts INTEGER, used_pct REAL, resets_at INTEGER);
`}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	for ; v < len(migrations); v++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", v+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
