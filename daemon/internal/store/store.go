// Package store persists projects, sessions and agents in SQLite (DESIGN §10.2).
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	_ "modernc.org/sqlite"
)

// ErrNotFound is errs.NotFound, so callers can use either.
var ErrNotFound = errs.NotFound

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

// migrations are append-only once released; index i brings the schema to
// user_version i+1. Migration 1 was rewritten for ADR 0004 before release.
var migrations = []string{`
CREATE TABLE projects (
  id TEXT PRIMARY KEY, name TEXT, root TEXT NOT NULL,
  source TEXT NOT NULL, vcs TEXT NOT NULL DEFAULT '', remote TEXT NOT NULL DEFAULT '',
  created_at INTEGER
);
CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  title TEXT, created_at INTEGER, updated_at INTEGER, ended_at INTEGER
);
CREATE INDEX sessions_project ON sessions(project_id);
CREATE TABLE agents (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, state TEXT NOT NULL, attention INTEGER DEFAULT 0,
  mux_session TEXT, mux_window TEXT, mux_pane TEXT,
  agent_session_id TEXT, transcript_path TEXT, cwd TEXT, worktree TEXT, branch TEXT,
  soft_limit_usd REAL, hard_limit_usd REAL,
  created_at INTEGER, updated_at INTEGER, ended_at INTEGER
);
CREATE INDEX agents_session ON agents(session_id);
CREATE INDEX agents_mux ON agents(mux_session);
CREATE TABLE subagents (
  agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  id TEXT NOT NULL, type TEXT, description TEXT, state TEXT, transcript_path TEXT,
  started_at INTEGER, ended_at INTEGER,
  PRIMARY KEY (agent_id, id)
);
CREATE TABLE events (id INTEGER PRIMARY KEY, agent_id TEXT, ts INTEGER, kind TEXT, payload TEXT);
CREATE TABLE usage_samples (
  agent_id TEXT, ts INTEGER, cost_usd REAL, cost_estimated INTEGER,
  input_tokens INTEGER, output_tokens INTEGER, ctx_used_pct REAL, model TEXT
);
CREATE TABLE account_quota (agent TEXT, bucket TEXT, ts INTEGER, used_pct REAL, resets_at INTEGER);
`, `
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`, `
ALTER TABLE agents DROP COLUMN soft_limit_usd;
ALTER TABLE agents DROP COLUMN hard_limit_usd;
ALTER TABLE agents ADD COLUMN task TEXT;
ALTER TABLE agents ADD COLUMN warn_pct REAL;
ALTER TABLE agents ADD COLUMN stop_pct REAL;
ALTER TABLE agents ADD COLUMN sub_warn_pct REAL;
ALTER TABLE agents ADD COLUMN stopped INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agents ADD COLUMN alert TEXT NOT NULL DEFAULT '';
DROP TABLE usage_samples;
CREATE TABLE usage (
  agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  owner TEXT NOT NULL,
  path TEXT NOT NULL DEFAULT '', read_to INTEGER NOT NULL DEFAULT 0, last_id TEXT NOT NULL DEFAULT '', last TEXT NOT NULL DEFAULT '{}',
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0, cache_write_tokens INTEGER NOT NULL DEFAULT 0,
  share_5h REAL NOT NULL DEFAULT 0, share_week REAL NOT NULL DEFAULT 0, warned INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (agent_id, owner)
);
ALTER TABLE account_quota RENAME COLUMN agent TO pool;
CREATE INDEX account_quota_pool ON account_quota(pool, bucket, ts);
`, `
CREATE TABLE phones (
  endpoint TEXT PRIMARY KEY, key TEXT NOT NULL, auth TEXT NOT NULL,
  device TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL
);
`, `
CREATE TABLE devices (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE,
  created INTEGER NOT NULL, last_used INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE phones ADD COLUMN paired_device TEXT NOT NULL DEFAULT '';
`, `
ALTER TABLE projects ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
`, `
ALTER TABLE agents ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE agents ADD COLUMN effort TEXT NOT NULL DEFAULT '';
ALTER TABLE agents ADD COLUMN role TEXT NOT NULL DEFAULT '';
ALTER TABLE agents ADD COLUMN team_key TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN team TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE blueprints (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, team TEXT NOT NULL,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
`, `
CREATE TABLE crons (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  schedule TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  kind TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  effort TEXT NOT NULL DEFAULT '',
  mode TEXT NOT NULL DEFAULT '',
  team TEXT NOT NULL DEFAULT '',
  prompt TEXT NOT NULL DEFAULT '',
  worktree INTEGER NOT NULL DEFAULT 0,
  stop_pct REAL,
  last_run_at INTEGER NOT NULL DEFAULT 0,
  last_session_id TEXT NOT NULL DEFAULT '',
  last_status TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX crons_project ON crons(project_id);
CREATE TABLE cron_runs (
  id TEXT PRIMARY KEY,
  cron_id TEXT NOT NULL REFERENCES crons(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  started_at INTEGER NOT NULL
);
CREATE INDEX cron_runs_cron ON cron_runs(cron_id, started_at DESC);
CREATE TABLE recipes (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  effort TEXT NOT NULL DEFAULT '',
  mode TEXT NOT NULL DEFAULT '',
  team TEXT NOT NULL DEFAULT '',
  prompt TEXT NOT NULL DEFAULT '',
  worktree INTEGER NOT NULL DEFAULT 0,
  stop_pct REAL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
`, `
CREATE TABLE handoffs (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  from_agent TEXT NOT NULL,
  by_role TEXT NOT NULL DEFAULT '',
  to_agent TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL,
  kind TEXT NOT NULL,
  device TEXT NOT NULL DEFAULT '',
  remote_session TEXT NOT NULL DEFAULT '',
  remote_agent TEXT NOT NULL DEFAULT '',
  remote_reply TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  done_at INTEGER NOT NULL DEFAULT 0,
  fresh INTEGER NOT NULL DEFAULT 0,
  worktree TEXT NOT NULL DEFAULT '',
  branch TEXT NOT NULL DEFAULT '',
  files TEXT NOT NULL DEFAULT '[]',
  tokens INTEGER NOT NULL DEFAULT 0,
  wt_commits INTEGER NOT NULL DEFAULT 0,
  wt_dirty INTEGER NOT NULL DEFAULT 0,
  wt_stat TEXT NOT NULL DEFAULT ''
);
CREATE INDEX handoffs_session ON handoffs(session_id, at);
`, `
CREATE TABLE team_notes (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  by_role TEXT NOT NULL,
  text TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX team_notes_session ON team_notes(session_id, at);
`, `
ALTER TABLE sessions ADD COLUMN factory TEXT NOT NULL DEFAULT '';
CREATE TABLE memories (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  topic TEXT NOT NULL DEFAULT 'general',
  title TEXT NOT NULL,
  body TEXT NOT NULL,
  author TEXT NOT NULL DEFAULT 'user',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX memories_project ON memories(project_id, updated_at DESC);
CREATE VIRTUAL TABLE memories_fts USING fts5(title, body, topic, content='memories', content_rowid='rowid');
CREATE TRIGGER memories_ai AFTER INSERT ON memories BEGIN
  INSERT INTO memories_fts(rowid, title, body, topic) VALUES (new.rowid, new.title, new.body, new.topic);
END;
CREATE TRIGGER memories_ad AFTER DELETE ON memories BEGIN
  INSERT INTO memories_fts(memories_fts, rowid, title, body, topic) VALUES ('delete', old.rowid, old.title, old.body, old.topic);
END;
CREATE TRIGGER memories_au AFTER UPDATE ON memories BEGIN
  INSERT INTO memories_fts(memories_fts, rowid, title, body, topic) VALUES ('delete', old.rowid, old.title, old.body, old.topic);
  INSERT INTO memories_fts(rowid, title, body, topic) VALUES (new.rowid, new.title, new.body, new.topic);
END;
CREATE TABLE team_messages (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  from_role TEXT NOT NULL,
  to_role TEXT NOT NULL,
  body TEXT NOT NULL,
  read_at INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL
);
CREATE INDEX team_messages_session ON team_messages(session_id, to_role, read_at, at);
`, `
ALTER TABLE memories ADD COLUMN topic_key TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN revisions INTEGER NOT NULL DEFAULT 1;
CREATE UNIQUE INDEX memories_project_key ON memories(project_id, topic_key) WHERE topic_key != '';
`, `
ALTER TABLE handoffs ADD COLUMN gate_alerts TEXT NOT NULL DEFAULT '[]';
`, `
ALTER TABLE agents ADD COLUMN runtime TEXT NOT NULL DEFAULT 'pty';
ALTER TABLE crons ADD COLUMN run_mode TEXT NOT NULL DEFAULT 'agent';
ALTER TABLE crons ADD COLUMN script_cmd TEXT NOT NULL DEFAULT '';
ALTER TABLE crons ADD COLUMN wake_on TEXT NOT NULL DEFAULT 'nonzero';
ALTER TABLE crons ADD COLUMN notify_always INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cron_runs ADD COLUMN exit_code INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cron_runs ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cron_runs ADD COLUMN output_tail TEXT NOT NULL DEFAULT '';
`, `
ALTER TABLE sessions ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN snoozed_until INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN settled INTEGER NOT NULL DEFAULT 0;
`, `
ALTER TABLE agents ADD COLUMN mode TEXT NOT NULL DEFAULT '';
`, `
ALTER TABLE agents ADD COLUMN week_warn_pct REAL;
ALTER TABLE agents ADD COLUMN week_stop_pct REAL;
`, `
ALTER TABLE agents ADD COLUMN account_stop_pct REAL;
`, `
CREATE TABLE quota_read (pool TEXT NOT NULL, bucket TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (pool, bucket));
INSERT INTO quota_read SELECT pool, bucket, MAX(ts) FROM account_quota
  WHERE NOT (used_pct = 0 AND COALESCE(resets_at, 0) = 0) GROUP BY pool, bucket;
`, `
ALTER TABLE sessions ADD COLUMN limits TEXT NOT NULL DEFAULT '';
`, `
ALTER TABLE agents ADD COLUMN stop_tokens INTEGER;
ALTER TABLE agents ADD COLUMN stop_usd REAL;
ALTER TABLE agents ADD COLUMN cost_usd REAL NOT NULL DEFAULT 0;
ALTER TABLE agents ADD COLUMN cost_conv REAL NOT NULL DEFAULT 0;
`, `
ALTER TABLE quota_read ADD COLUMN minutes INTEGER NOT NULL DEFAULT 0;
`, `
ALTER TABLE agents ADD COLUMN needs_brief INTEGER NOT NULL DEFAULT 0;
ALTER TABLE handoffs ADD COLUMN reply TEXT NOT NULL DEFAULT '';
ALTER TABLE handoffs ADD COLUMN conversation TEXT NOT NULL DEFAULT '';
ALTER TABLE handoffs ADD COLUMN transcript TEXT NOT NULL DEFAULT '';
ALTER TABLE handoffs ADD COLUMN keep INTEGER NOT NULL DEFAULT 0;
ALTER TABLE handoffs ADD COLUMN verified TEXT NOT NULL DEFAULT '';
ALTER TABLE handoffs ADD COLUMN verified_by TEXT NOT NULL DEFAULT '';
ALTER TABLE handoffs ADD COLUMN verify_note TEXT NOT NULL DEFAULT '';
ALTER TABLE handoffs ADD COLUMN merged_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX handoffs_agent ON handoffs(to_agent, at);
CREATE TABLE conversations (
  agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  id TEXT NOT NULL, transcript TEXT NOT NULL,
  started_at INTEGER NOT NULL, title TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (agent_id, id)
);
INSERT INTO conversations (agent_id, id, transcript, started_at)
  SELECT id, agent_session_id, transcript_path, COALESCE(created_at, 0) FROM agents
  WHERE COALESCE(agent_session_id, '') != '' AND COALESCE(transcript_path, '') != '';
CREATE TRIGGER conversations_agents_au AFTER UPDATE OF agent_session_id, transcript_path ON agents
WHEN COALESCE(new.agent_session_id, '') != '' AND COALESCE(new.transcript_path, '') != ''
  AND (new.agent_session_id IS NOT old.agent_session_id OR new.transcript_path IS NOT old.transcript_path)
BEGIN
  INSERT INTO conversations (agent_id, id, transcript, started_at)
  VALUES (new.id, new.agent_session_id, new.transcript_path, CAST(strftime('%s', 'now') AS INTEGER))
  ON CONFLICT(agent_id, id) DO UPDATE SET transcript = excluded.transcript;
END;
`, `
CREATE TABLE checkpoints (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  conversation TEXT NOT NULL DEFAULT '',
  cwd TEXT NOT NULL,
  worktree TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL,
  commit_sha TEXT NOT NULL,
  tree_sha TEXT NOT NULL,
  head_sha TEXT NOT NULL DEFAULT '',
  prompt TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'turn',
  created_at INTEGER NOT NULL
);
CREATE INDEX checkpoints_agent ON checkpoints(agent_id, created_at DESC);
CREATE INDEX checkpoints_session ON checkpoints(session_id, created_at DESC);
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
