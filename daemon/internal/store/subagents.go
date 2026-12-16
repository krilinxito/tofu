package store

import (
	"context"
	"database/sql"
	"errors"
)

// Subagent runs inside an agent's own process (DESIGN §9.5); Tofu only
// shows it. Its id is the agent's own.
type Subagent struct {
	AgentID     string   `json:"-"`
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	State       string   `json:"state"` // working | ended
	Transcript  string   `json:"-"`
	StartedAt   int64    `json:"started_at"`
	EndedAt     int64    `json:"ended_at,omitempty"`
	Usage       *Use     `json:"usage,omitempty"`   // filled in by the session registry
	Context     *Context `json:"context,omitempty"` // likewise
}

const subagentCols = `agent_id, id, COALESCE(type,''), COALESCE(description,''), COALESCE(state,''),
COALESCE(transcript_path,''), COALESCE(started_at,0), COALESCE(ended_at,0)`

func scanSubagent(sc interface{ Scan(...any) error }) (Subagent, error) {
	var x Subagent
	err := sc.Scan(&x.AgentID, &x.ID, &x.Type, &x.Description, &x.State, &x.Transcript, &x.StartedAt, &x.EndedAt)
	return x, err
}

// PutSubagent inserts or replaces a subagent.
func (s *Store) PutSubagent(ctx context.Context, x Subagent) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO subagents (agent_id, id, type, description, state, transcript_path, started_at, ended_at)
VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, 0))
ON CONFLICT (agent_id, id) DO UPDATE SET type = excluded.type, description = excluded.description,
  state = excluded.state, transcript_path = excluded.transcript_path,
  started_at = excluded.started_at, ended_at = excluded.ended_at`,
		x.AgentID, x.ID, x.Type, x.Description, x.State, x.Transcript, x.StartedAt, x.EndedAt)
	return err
}

// ListSubagents returns an agent's running subagents plus the `recent` most
// recently finished ones, oldest first.
func (s *Store) ListSubagents(ctx context.Context, agent string, recent int) ([]Subagent, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT `+subagentCols+` FROM subagents WHERE agent_id = ?1 AND (ended_at IS NULL OR rowid IN (
  SELECT rowid FROM subagents WHERE agent_id = ?1 AND ended_at IS NOT NULL ORDER BY ended_at DESC, rowid DESC LIMIT ?2))
ORDER BY started_at, rowid`, agent, recent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Subagent{}
	for rows.Next() {
		x, err := scanSubagent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// GetSubagent returns one subagent, or ErrNotFound.
func (s *Store) GetSubagent(ctx context.Context, agent, id string) (Subagent, error) {
	x, err := scanSubagent(s.db.QueryRowContext(ctx,
		`SELECT `+subagentCols+` FROM subagents WHERE agent_id = ? AND id = ?`, agent, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// EndSubagents marks all of an agent's running subagents as ended.
func (s *Store) EndSubagents(ctx context.Context, agent string, at int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE subagents SET state = 'ended', ended_at = ? WHERE agent_id = ? AND ended_at IS NULL`, at, agent)
	return err
}

// AddEvent records a state change. Payloads are never stored: they can hold
// prompts and file contents.
func (s *Store) AddEvent(ctx context.Context, agent string, at int64, kind string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO events (agent_id, ts, kind) VALUES (?, ?, ?)`, agent, at, kind)
	return err
}

// PruneEvents deletes events older than cutoff.
func (s *Store) PruneEvents(ctx context.Context, cutoff int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE ts < ?`, cutoff)
	return err
}
