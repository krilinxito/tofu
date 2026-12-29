package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// CronRun statuses.
const (
	CronStatusStarted      = "started"
	CronStatusError        = "error"
	CronStatusSkippedClean = "skipped_clean" // wake_gate check passed at 0 tokens (ADR 0038)
	CronStatusScriptOK     = "script_ok"     // script-only cron passed at 0 tokens
	CronStatusScriptFailed = "script_failed" // script-only cron failed at 0 tokens
)

// Cron run modes (ADR 0038).
const (
	CronRunModeWakeGate = "wake_gate" // default: run script/checks first, wake AI only on condition
	CronRunModeScript   = "script"    // 0-token script only, never wakes an LLM
	CronRunModeAgent    = "agent"     // legacy: wake AI directly
)

// Wake-gate trigger conditions (ADR 0038).
const (
	CronWakeOnNonZero = "nonzero" // wake AI only when check/script exits non-zero (default)
	CronWakeOnOutput  = "output"  // wake AI only when stdout/output is non-empty
	CronWakeOnAlways  = "always"  // run script to pre-digest output, then always wake AI
)

// Cron is a scheduled task that runs on a 5-field cron schedule.
type Cron struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ProjectID     string   `json:"project"`
	Schedule      string   `json:"schedule"`
	Enabled       bool     `json:"enabled"`
	RunMode       string   `json:"run_mode,omitempty"`      // wake_gate | script | agent (ADR 0038)
	ScriptCmd     string   `json:"script_cmd,omitempty"`    // optional shell command; empty = run .tofu/checks/
	WakeOn        string   `json:"wake_on,omitempty"`       // nonzero | output | always
	NotifyAlways  bool     `json:"notify_always,omitempty"` // script mode: notify even on exit 0
	Kind          string   `json:"kind,omitempty"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
	Mode          string   `json:"mode,omitempty"`
	Team          *Team    `json:"team,omitempty"`
	Prompt        string   `json:"prompt,omitempty"`
	Worktree      bool     `json:"worktree,omitempty"`
	StopPct       *float64 `json:"stop_pct,omitempty"`
	LastRunAt     int64    `json:"last_run_at,omitempty"`
	LastSessionID string   `json:"last_session_id,omitempty"`
	LastStatus    string   `json:"last_status,omitempty"`
	LastError     string   `json:"last_error,omitempty"`
	CreatedAt     int64    `json:"created_at"`
	UpdatedAt     int64    `json:"updated_at"`
}

// CronRun records one firing of a cron job.
type CronRun struct {
	ID         string `json:"id"`
	CronID     string `json:"cron_id"`
	SessionID  string `json:"session_id,omitempty"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	ExitCode   int    `json:"exit_code,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	OutputTail string `json:"output_tail,omitempty"`
	StartedAt  int64  `json:"started_at"`
}

// Recipe is a reusable session launch template (solo agent or team).
type Recipe struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Model       string   `json:"model,omitempty"`
	Effort      string   `json:"effort,omitempty"`
	Mode        string   `json:"mode,omitempty"`
	Team        *Team    `json:"team,omitempty"`
	Prompt      string   `json:"prompt,omitempty"`
	Worktree    bool     `json:"worktree,omitempty"`
	StopPct     *float64 `json:"stop_pct,omitempty"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

const cronCols = `id, name, project_id, schedule, enabled, COALESCE(run_mode,'agent'), COALESCE(script_cmd,''), COALESCE(wake_on,'nonzero'), COALESCE(notify_always,0), kind, model, effort, mode, team, prompt, worktree, stop_pct,
last_run_at, last_session_id, last_status, last_error, created_at, updated_at`

func scanCron(sc interface{ Scan(...any) error }) (Cron, error) {
	var c Cron
	var team string
	err := sc.Scan(
		&c.ID, &c.Name, &c.ProjectID, &c.Schedule, &c.Enabled,
		&c.RunMode, &c.ScriptCmd, &c.WakeOn, &c.NotifyAlways,
		&c.Kind, &c.Model, &c.Effort, &c.Mode, &team, &c.Prompt, &c.Worktree, &c.StopPct,
		&c.LastRunAt, &c.LastSessionID, &c.LastStatus, &c.LastError, &c.CreatedAt, &c.UpdatedAt,
	)
	if c.RunMode == "" {
		c.RunMode = CronRunModeAgent
	}
	if c.WakeOn == "" {
		c.WakeOn = CronWakeOnNonZero
	}
	if err == nil && team != "" {
		var t Team
		if json.Unmarshal([]byte(team), &t) == nil {
			c.Team = &t
		}
	}
	return c, err
}

// ListCrons returns crons ordered by name. Empty project returns all crons.
func (s *Store) ListCrons(ctx context.Context, project string) ([]Cron, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+cronCols+` FROM crons WHERE (? = '' OR project_id = ?) ORDER BY name COLLATE NOCASE, id`,
		project, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Cron{}
	for rows.Next() {
		c, err := scanCron(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCron returns one cron by id, or ErrNotFound.
func (s *Store) GetCron(ctx context.Context, id string) (Cron, error) {
	c, err := scanCron(s.db.QueryRowContext(ctx, `SELECT `+cronCols+` FROM crons WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// PutCron inserts or updates a cron job.
func (s *Store) PutCron(ctx context.Context, c Cron) error {
	rm := c.RunMode
	if rm == "" {
		rm = CronRunModeAgent
	}
	wo := c.WakeOn
	if wo == "" {
		wo = CronWakeOnNonZero
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO crons (id, name, project_id, schedule, enabled, run_mode, script_cmd, wake_on, notify_always, kind, model, effort, mode, team, prompt, worktree, stop_pct,
  last_run_at, last_session_id, last_status, last_error, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  name = excluded.name,
  project_id = excluded.project_id,
  schedule = excluded.schedule,
  enabled = excluded.enabled,
  run_mode = excluded.run_mode,
  script_cmd = excluded.script_cmd,
  wake_on = excluded.wake_on,
  notify_always = excluded.notify_always,
  kind = excluded.kind,
  model = excluded.model,
  effort = excluded.effort,
  mode = excluded.mode,
  team = excluded.team,
  prompt = excluded.prompt,
  worktree = excluded.worktree,
  stop_pct = excluded.stop_pct,
  last_run_at = excluded.last_run_at,
  last_session_id = excluded.last_session_id,
  last_status = excluded.last_status,
  last_error = excluded.last_error,
  updated_at = excluded.updated_at`,
		c.ID, c.Name, c.ProjectID, c.Schedule, c.Enabled, rm, c.ScriptCmd, wo, c.NotifyAlways,
		c.Kind, c.Model, c.Effort, c.Mode, teamJSON(c.Team), c.Prompt, c.Worktree, c.StopPct,
		c.LastRunAt, c.LastSessionID, c.LastStatus, c.LastError, c.CreatedAt, c.UpdatedAt)
	return err
}

// DeleteCron removes a cron job and, by cascade, its run history.
func (s *Store) DeleteCron(ctx context.Context, id string) error {
	return one(s.db.ExecContext(ctx, `DELETE FROM crons WHERE id = ?`, id))
}

// InsertCronRun appends one run record for a cron job.
func (s *Store) InsertCronRun(ctx context.Context, r CronRun) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO cron_runs (id, cron_id, session_id, status, error, exit_code, duration_ms, output_tail, started_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.CronID, r.SessionID, r.Status, r.Error, r.ExitCode, r.DurationMs, r.OutputTail, r.StartedAt)
	return err
}

// ListCronRuns returns runs for cronID newest first. A limit <= 0 returns all runs.
func (s *Store) ListCronRuns(ctx context.Context, cronID string, limit int) ([]CronRun, error) {
	q := `SELECT id, cron_id, session_id, status, error, COALESCE(exit_code,0), COALESCE(duration_ms,0), COALESCE(output_tail,''), started_at FROM cron_runs WHERE cron_id = ? ORDER BY started_at DESC, rowid DESC`
	var (
		rows *sql.Rows
		err  error
	)
	if limit > 0 {
		rows, err = s.db.QueryContext(ctx, q+` LIMIT ?`, cronID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, q, cronID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CronRun{}
	for rows.Next() {
		var r CronRun
		if err := rows.Scan(&r.ID, &r.CronID, &r.SessionID, &r.Status, &r.Error, &r.ExitCode, &r.DurationMs, &r.OutputTail, &r.StartedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const recipeCols = `id, name, description, kind, model, effort, mode, team, prompt, worktree, stop_pct, created_at, updated_at`

func scanRecipe(sc interface{ Scan(...any) error }) (Recipe, error) {
	var r Recipe
	var team string
	err := sc.Scan(
		&r.ID, &r.Name, &r.Description,
		&r.Kind, &r.Model, &r.Effort, &r.Mode, &team, &r.Prompt, &r.Worktree, &r.StopPct,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if err == nil && team != "" {
		var t Team
		if json.Unmarshal([]byte(team), &t) == nil {
			r.Team = &t
		}
	}
	return r, err
}

// ListRecipes returns all saved recipes ordered by name.
func (s *Store) ListRecipes(ctx context.Context) ([]Recipe, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+recipeCols+` FROM recipes ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Recipe{}
	for rows.Next() {
		r, err := scanRecipe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRecipe returns one recipe by id, or ErrNotFound.
func (s *Store) GetRecipe(ctx context.Context, id string) (Recipe, error) {
	r, err := scanRecipe(s.db.QueryRowContext(ctx, `SELECT `+recipeCols+` FROM recipes WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// PutRecipe inserts or updates a recipe.
func (s *Store) PutRecipe(ctx context.Context, r Recipe) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO recipes (id, name, description, kind, model, effort, mode, team, prompt, worktree, stop_pct, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  name = excluded.name,
  description = excluded.description,
  kind = excluded.kind,
  model = excluded.model,
  effort = excluded.effort,
  mode = excluded.mode,
  team = excluded.team,
  prompt = excluded.prompt,
  worktree = excluded.worktree,
  stop_pct = excluded.stop_pct,
  updated_at = excluded.updated_at`,
		r.ID, r.Name, r.Description,
		r.Kind, r.Model, r.Effort, r.Mode, teamJSON(r.Team), r.Prompt, r.Worktree, r.StopPct,
		r.CreatedAt, r.UpdatedAt)
	return err
}

// DeleteRecipe removes a recipe, returning ErrNotFound if absent.
func (s *Store) DeleteRecipe(ctx context.Context, id string) error {
	return one(s.db.ExecContext(ctx, `DELETE FROM recipes WHERE id = ?`, id))
}
