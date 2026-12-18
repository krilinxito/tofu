package cron

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	tickInterval   = 20 * time.Second
	maxNameRunes   = 80
	maxDescRunes   = 400
	maxPromptBytes = 16 << 10
)

var (
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]-]{0,79}$`)
	efforts   = map[string][]string{
		"claude": {"low", "medium", "high", "xhigh", "max"},
		"agy":    {"none", "low", "medium", "high", "xhigh", "max"},
	}
	modes = []string{"accept-edits", "auto", "plan"}
)

// Scheduler evaluates stored cron jobs against the local clock and launches
// sessions through the session registry. Each trigger starts at most one
// session; failed runs are recorded and never automatically retried.
type Scheduler struct {
	Store    *store.Store
	Registry *session.Registry
	Now      func() time.Time

	mu        sync.Mutex
	lastFired map[string]int64 // cron id -> unix minute (unix / 60)
}

// New constructs a Scheduler. If now is nil, time.Now is used.
func New(st *store.Store, reg *session.Registry, now func() time.Time) *Scheduler {
	if now == nil {
		now = time.Now
	}
	return &Scheduler{
		Store:     st,
		Registry:  reg,
		Now:       now,
		lastFired: map[string]int64{},
	}
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ValidateCron checks and tidies a cron definition before saving it.
func ValidateCron(c *store.Cron) error {
	if c == nil {
		return fmt.Errorf("%w: cron is required", errs.BadRequest)
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || utf8.RuneCountInString(c.Name) > maxNameRunes {
		return fmt.Errorf("%w: cron name must be 1 to %d characters", errs.BadRequest, maxNameRunes)
	}
	c.ProjectID = strings.TrimSpace(c.ProjectID)
	if c.ProjectID == "" {
		return fmt.Errorf("%w: cron project is required", errs.BadRequest)
	}
	c.Schedule = strings.TrimSpace(c.Schedule)
	if _, err := Parse(c.Schedule); err != nil {
		return err
	}
	c.Prompt = strings.TrimSpace(c.Prompt)
	if len(c.Prompt) > maxPromptBytes {
		return fmt.Errorf("%w: prompt is too long (%d bytes max)", errs.BadRequest, maxPromptBytes)
	}
	if err := validateAgentOrTeam(&c.Kind, &c.Model, &c.Effort, &c.Mode, c.Team); err != nil {
		return err
	}
	if err := validateStopPct(c.StopPct); err != nil {
		return err
	}
	return nil
}

// ValidateRecipe checks and tidies a recipe definition before saving it.
func ValidateRecipe(r *store.Recipe) error {
	if r == nil {
		return fmt.Errorf("%w: recipe is required", errs.BadRequest)
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || utf8.RuneCountInString(r.Name) > maxNameRunes {
		return fmt.Errorf("%w: recipe name must be 1 to %d characters", errs.BadRequest, maxNameRunes)
	}
	r.Description = strings.TrimSpace(r.Description)
	if utf8.RuneCountInString(r.Description) > maxDescRunes {
		return fmt.Errorf("%w: recipe description must be at most %d characters", errs.BadRequest, maxDescRunes)
	}
	r.Prompt = strings.TrimSpace(r.Prompt)
	if len(r.Prompt) > maxPromptBytes {
		return fmt.Errorf("%w: prompt is too long (%d bytes max)", errs.BadRequest, maxPromptBytes)
	}
	if err := validateAgentOrTeam(&r.Kind, &r.Model, &r.Effort, &r.Mode, r.Team); err != nil {
		return err
	}
	if err := validateStopPct(r.StopPct); err != nil {
		return err
	}
	return nil
}

func validateAgentOrTeam(kind, model, effort, mode *string, team *store.Team) error {
	if team != nil {
		return session.CheckTeam(team)
	}
	*kind = strings.TrimSpace(*kind)
	*model = strings.TrimSpace(*model)
	*effort = strings.TrimSpace(*effort)
	*mode = strings.TrimSpace(*mode)
	switch *kind {
	case "claude", "agy", "opencode", "codex":
	default:
		return fmt.Errorf("%w: agent kind must be one of claude, agy, opencode, codex (got %q)", errs.BadRequest, *kind)
	}
	if *kind == "opencode" && *model+*effort+*mode != "" {
		return fmt.Errorf("%w: opencode selects its model inside the session", errs.BadRequest)
	}
	if *model != "" && !modelName.MatchString(*model) {
		return fmt.Errorf("%w: %q is not a valid model name", errs.BadRequest, *model)
	}
	if *effort != "" && !slices.Contains(efforts[*kind], *effort) {
		if len(efforts[*kind]) == 0 {
			return fmt.Errorf("%w: %s does not take --effort", errs.BadRequest, *kind)
		}
		return fmt.Errorf("%w: %s takes effort %s", errs.BadRequest, *kind, strings.Join(efforts[*kind], ", "))
	}
	if *mode != "" && (*kind != "agy" || !slices.Contains(modes, *mode)) {
		return fmt.Errorf("%w: only agy has a mode (%s)", errs.BadRequest, strings.Join(modes, ", "))
	}
	if session.FixedEffort(*kind, *model) != "" {
		*effort = ""
	}
	return nil
}

func validateStopPct(v *float64) error {
	if v != nil && !(*v >= 0 && *v <= 1000) {
		return fmt.Errorf("%w: stop_pct must be between 0 and 1000", errs.BadRequest)
	}
	return nil
}

// Watch evaluates enabled crons every 20 seconds until ctx is cancelled.
// It only fires while the machine is powered on; missed runs are never
// caught up and failed runs are never retried.
func (s *Scheduler) Watch(ctx context.Context) {
	s.Tick(ctx)
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

// Tick evaluates all enabled crons against the current minute and fires any
// matching cron that has not already run in this minute.
func (s *Scheduler) Tick(ctx context.Context) {
	now := s.now()
	curMin := now.Unix() / 60

	s.pruneLastFired(curMin)

	crons, err := s.Store.ListCrons(ctx, "")
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("cron tick list failed", "err", err)
		}
		return
	}
	for _, c := range crons {
		if !c.Enabled {
			continue
		}
		sched, err := Parse(c.Schedule)
		if err != nil {
			slog.Warn("cron has invalid schedule", "cron", c.ID, "schedule", c.Schedule, "err", err)
			continue
		}
		if !sched.Matches(now) {
			continue
		}
		if c.LastRunAt > 0 && c.LastRunAt/60 == curMin {
			continue
		}
		if !s.claimMinute(c.ID, curMin) {
			continue
		}
		if _, err := s.fire(ctx, c, now); err != nil {
			slog.Warn("cron run failed", "cron", c.ID, "name", c.Name, "err", err)
		}
	}
}

// RunNow triggers a cron job immediately, even if it is disabled.
func (s *Scheduler) RunNow(ctx context.Context, id string) (store.CronRun, error) {
	c, err := s.Store.GetCron(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.CronRun{}, fmt.Errorf("%w: no cron %s", errs.NotFound, id)
		}
		return store.CronRun{}, err
	}
	return s.fire(ctx, c, s.now())
}

func (s *Scheduler) claimMinute(id string, curMin int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastFired == nil {
		s.lastFired = map[string]int64{}
	}
	if prev, ok := s.lastFired[id]; ok && prev == curMin {
		return false
	}
	s.lastFired[id] = curMin
	return true
}

func (s *Scheduler) pruneLastFired(curMin int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, m := range s.lastFired {
		if m < curMin {
			delete(s.lastFired, id)
		}
	}
}

// fire executes one cron trigger, starting at most one session and recording
// the outcome. It never retries on failure.
func (s *Scheduler) fire(ctx context.Context, c store.Cron, now time.Time) (store.CronRun, error) {
	var (
		v   session.View
		err error
	)
	switch {
	case c.Team != nil:
		v, err = s.Registry.Create(ctx, session.CreateOpts{
			Project: c.ProjectID,
			Title:   c.Name,
			Team:    c.Team,
			Task:    c.Prompt,
		})
		if err == nil && c.StopPct != nil && len(v.Agents) > 0 {
			if _, berr := s.Registry.SetBudget(ctx, v.ID, v.Agents[0].ID, session.BudgetPatch{StopPct: c.StopPct}); berr != nil {
				slog.Warn("cron apply stop_pct to team orchestrator", "cron", c.ID, "session", v.ID, "err", berr)
			}
		}
	case c.Worktree || c.StopPct != nil:
		v, err = s.Registry.Create(ctx, session.CreateOpts{
			Project: c.ProjectID,
			Title:   c.Name,
		})
		if err == nil {
			add := session.AddOpts{
				Kind:    c.Kind,
				Model:   c.Model,
				Effort:  c.Effort,
				Mode:    c.Mode,
				Task:    c.Prompt,
				StopPct: c.StopPct,
			}
			if c.Worktree {
				add.Worktree = cronWorktreeSlug(c)
			}
			if _, err = s.Registry.AddAgent(ctx, v.ID, add); err != nil {
				if _, e := s.Registry.End(ctx, v.ID); e == nil {
					_ = s.Registry.Delete(ctx, v.ID)
				}
				v = session.View{}
			}
		}
	default:
		v, err = s.Registry.Create(ctx, session.CreateOpts{
			Project: c.ProjectID,
			Title:   c.Name,
			Agent:   c.Kind,
			Model:   c.Model,
			Effort:  c.Effort,
			Mode:    c.Mode,
			Task:    c.Prompt,
		})
	}

	run := store.CronRun{
		ID:        session.NewULID(now),
		CronID:    c.ID,
		StartedAt: now.Unix(),
	}
	if err != nil {
		run.Status = store.CronStatusError
		run.Error = err.Error()
	} else {
		run.SessionID = v.ID
		run.Status = store.CronStatusStarted
	}

	if rerr := s.Store.InsertCronRun(ctx, run); rerr != nil {
		slog.Warn("record cron run", "cron", c.ID, "err", rerr)
	}
	if latest, gerr := s.Store.GetCron(ctx, c.ID); gerr == nil {
		latest.LastRunAt = now.Unix()
		latest.LastSessionID = run.SessionID
		latest.LastStatus = run.Status
		latest.LastError = run.Error
		if perr := s.Store.PutCron(ctx, latest); perr != nil {
			slog.Warn("update cron last run", "cron", c.ID, "err", perr)
		}
	}
	return run, err
}

func cronWorktreeSlug(c store.Cron) string {
	if slug := project.WorktreeSlug(c.Name); slug != "" {
		return project.WorktreeSlug("cron-" + slug)
	}
	if slug := project.WorktreeSlug("cron-" + session.Short(c.ID)); slug != "" {
		return slug
	}
	return "cron"
}
