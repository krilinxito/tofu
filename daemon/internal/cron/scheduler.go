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

	"github.com/krilinxito/tofu/daemon/internal/board"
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
	maxScriptBytes = 2048
)

var (
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\[\]-]{0,119}$`)
	efforts   = map[string][]string{
		"claude":   {"low", "medium", "high", "xhigh", "max"},
		"agy":      {"none", "low", "medium", "high", "xhigh", "max"},
		"opencode": {"none", "minimal", "low", "medium", "high", "xhigh", "max"},
		"codex":    {"minimal", "low", "medium", "high", "xhigh", "max"},
	}
	modesByKind = map[string][]string{
		"agy":      {"default", "accept-edits", "auto", "plan", "bypass"},
		"claude":   {"default", "accept-edits", "auto", "plan", "bypass"},
		"codex":    {"default", "auto", "plan", "bypass"},
		"opencode": {"default", "plan", "bypass"},
	}
)

// Scheduler evaluates stored cron jobs against the local clock and runs
// script-only checks, 0-token wake-gate scripts, or sessions through the
// session registry (ADR 0027, ADR 0038). Failed runs are never auto-retried.
type Scheduler struct {
	Store    *store.Store
	Registry *session.Registry
	Now      func() time.Time
	Notify   func(ctx context.Context, title, body string)

	mu        sync.Mutex
	lastFired map[string]int64 // cron id -> unix minute (unix / 60)
	running   map[string]bool  // crons whose scheduled run hasn't finished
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
	c.ScriptCmd = strings.TrimSpace(c.ScriptCmd)
	if len(c.ScriptCmd) > maxScriptBytes {
		return fmt.Errorf("%w: script_cmd is too long (%d bytes max)", errs.BadRequest, maxScriptBytes)
	}
	c.RunMode = strings.ToLower(strings.TrimSpace(c.RunMode))
	if c.RunMode == "" {
		c.RunMode = store.CronRunModeAgent
	}
	switch c.RunMode {
	case store.CronRunModeScript, store.CronRunModeWakeGate, store.CronRunModeAgent:
	default:
		return fmt.Errorf("%w: run_mode must be script, wake_gate, or agent", errs.BadRequest)
	}
	c.WakeOn = strings.ToLower(strings.TrimSpace(c.WakeOn))
	if c.WakeOn == "" {
		c.WakeOn = store.CronWakeOnNonZero
	}
	switch c.WakeOn {
	case store.CronWakeOnNonZero, store.CronWakeOnOutput, store.CronWakeOnAlways:
	default:
		return fmt.Errorf("%w: wake_on must be nonzero, output, or always", errs.BadRequest)
	}
	if c.RunMode != store.CronRunModeScript {
		if err := validateAgentOrTeam(&c.Kind, &c.Model, &c.Effort, &c.Mode, c.Team); err != nil {
			return err
		}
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
	if *model != "" && !modelName.MatchString(*model) {
		return fmt.Errorf("%w: %q is not a valid model name", errs.BadRequest, *model)
	}
	if *effort != "" && !slices.Contains(efforts[*kind], *effort) {
		if len(efforts[*kind]) == 0 {
			return fmt.Errorf("%w: %s does not take --effort", errs.BadRequest, *kind)
		}
		return fmt.Errorf("%w: %s takes effort %s", errs.BadRequest, *kind, strings.Join(efforts[*kind], ", "))
	}
	if *mode != "" {
		allowed := modesByKind[*kind]
		if len(allowed) == 0 {
			return fmt.Errorf("%w: %s does not take a permission mode", errs.BadRequest, *kind)
		}
		if !slices.Contains(allowed, *mode) {
			return fmt.Errorf("%w: %s takes mode %s", errs.BadRequest, *kind, strings.Join(allowed, ", "))
		}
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
	s.start(ctx)
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.start(ctx) // doesn't wait: a slow run must not make others miss their minute
		}
	}
}

// Tick fires the crons due now and waits for their runs to finish.
func (s *Scheduler) Tick(ctx context.Context) { s.start(ctx).Wait() }

// start evaluates all enabled crons against the current minute and fires, each
// on its own, any matching cron that has not already run in this minute. A cron
// whose previous run is still going skips this one.
func (s *Scheduler) start(ctx context.Context) *sync.WaitGroup {
	runs := &sync.WaitGroup{}
	now := s.now()
	curMin := now.Unix() / 60

	s.pruneLastFired(curMin)

	crons, err := s.Store.ListCrons(ctx, "")
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("cron tick list failed", "err", err)
		}
		return runs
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
		if !s.setRunning(c.ID) {
			slog.Warn("cron skipped: its previous run is still going", "cron", c.ID, "name", c.Name)
			continue
		}
		runs.Go(func() {
			defer s.clearRunning(c.ID)
			if _, err := s.fire(ctx, c, now); err != nil {
				slog.Warn("cron run failed", "cron", c.ID, "name", c.Name, "err", err)
			}
		})
	}
	return runs
}

func (s *Scheduler) setRunning(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[id] {
		return false
	}
	if s.running == nil {
		s.running = map[string]bool{}
	}
	s.running[id] = true
	return true
}

func (s *Scheduler) clearRunning(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, id)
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

// fire executes one cron trigger (script-only, 0-token wake-gate, or direct
// agent session) and records the outcome. Never retries on failure (ADR 0038).
func (s *Scheduler) fire(ctx context.Context, c store.Cron, now time.Time) (store.CronRun, error) {
	runMode := c.RunMode
	if runMode == "" {
		runMode = store.CronRunModeAgent
	}
	run := store.CronRun{
		ID:        session.NewULID(now),
		CronID:    c.ID,
		StartedAt: now.Unix(),
	}

	var (
		err    error
		prompt = c.Prompt
	)

	if runMode == store.CronRunModeScript || runMode == store.CronRunModeWakeGate {
		proj, perr := s.Store.GetProject(ctx, c.ProjectID)
		if perr != nil {
			run.Status = store.CronStatusError
			run.Error = perr.Error()
			s.recordRun(ctx, c, run, now)
			return run, perr
		}
		exitCode, durMs, tail, runErr := runCronScript(ctx, proj.Root, c.ScriptCmd)
		run.ExitCode = exitCode
		run.DurationMs = durMs
		run.OutputTail = tail

		if runMode == store.CronRunModeScript {
			if exitCode == 0 && runErr == nil {
				run.Status = store.CronStatusScriptOK
				if c.NotifyAlways && s.Notify != nil {
					s.Notify(ctx, "Cron passed: "+c.Name, firstLineOr(tail, "Script exited 0 (0 tokens)."))
				}
			} else {
				run.Status = store.CronStatusScriptFailed
				if runErr != nil {
					run.Error = fmt.Sprintf("exit %d", exitCode)
				}
				if s.Notify != nil {
					s.Notify(ctx, "Cron failed: "+c.Name, firstLineOr(tail, fmt.Sprintf("Script exited %d (0 tokens).", exitCode)))
				}
			}
			s.recordRun(ctx, c, run, now)
			return run, nil
		}

		// wake_gate mode: wake AI only when WakeOn condition matches!
		wakeOn := c.WakeOn
		if wakeOn == "" {
			wakeOn = store.CronWakeOnNonZero
		}
		shouldWake := false
		switch wakeOn {
		case store.CronWakeOnAlways:
			shouldWake = true
		case store.CronWakeOnOutput:
			shouldWake = strings.TrimSpace(tail) != ""
		default: // nonzero
			shouldWake = exitCode != 0 || runErr != nil
		}
		if !shouldWake {
			run.Status = store.CronStatusSkippedClean
			s.recordRun(ctx, c, run, now)
			return run, nil
		}
		prompt = digestWakePrompt(c, exitCode, tail)
	}

	v, err := s.launchSession(ctx, c, prompt)
	if err != nil {
		run.Status = store.CronStatusError
		run.Error = err.Error()
	} else {
		run.SessionID = v.ID
		run.Status = store.CronStatusStarted
	}
	s.recordRun(ctx, c, run, now)
	return run, err
}

func (s *Scheduler) launchSession(ctx context.Context, c store.Cron, prompt string) (session.View, error) {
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
			Task:    prompt,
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
				Task:    prompt,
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
			Task:    prompt,
		})
	}
	return v, err
}

func (s *Scheduler) recordRun(ctx context.Context, c store.Cron, run store.CronRun, now time.Time) {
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
}

func runCronScript(ctx context.Context, projectRoot, scriptCmd string) (exitCode int, durMs int64, tail string, err error) {
	if strings.TrimSpace(scriptCmd) == "" {
		rep, rerr := board.RunChecks(ctx, projectRoot, projectRoot, "")
		if rerr != nil {
			return 1, rep.DurationMs, rerr.Error(), rerr
		}
		var lines []string
		for _, ch := range rep.Checks {
			if !ch.Passed {
				exitCode = ch.ExitCode
				if exitCode == 0 {
					exitCode = 1
				}
				lines = append(lines, fmt.Sprintf("[FAIL exit %d] %s\n%s", ch.ExitCode, ch.Name, ch.Tail))
			} else if ch.Tail != "" {
				lines = append(lines, fmt.Sprintf("[PASS] %s\n%s", ch.Name, ch.Tail))
			}
		}
		if !rep.Passed {
			return exitCode, rep.DurationMs, strings.TrimSpace(strings.Join(lines, "\n\n")), fmt.Errorf("checks failed")
		}
		return 0, rep.DurationMs, strings.TrimSpace(strings.Join(lines, "\n\n")), nil
	}
	return board.RunShellCommand(ctx, projectRoot, scriptCmd, 3*time.Minute)
}

func digestWakePrompt(c store.Cron, exitCode int, tail string) string {
	src := c.ScriptCmd
	if src == "" {
		src = ".tofu/checks/"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[Wake-Gate Cron: %s]\nCommand: %s\nExit code: %d\n", c.Name, src, exitCode)
	if t := strings.TrimSpace(tail); t != "" {
		fmt.Fprintf(&b, "\nPre-digested output:\n```\n%s\n```\n", t)
	}
	if p := strings.TrimSpace(c.Prompt); p != "" {
		fmt.Fprintf(&b, "\nInstructions:\n%s", p)
	} else {
		b.WriteString("\nInstructions:\nDiagnose and fix the issue reported above, then verify cleanly.")
	}
	out := b.String()
	if len(out) > maxPromptBytes {
		out = out[:maxPromptBytes]
	}
	return out
}

func firstLineOr(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160] + "..."
	}
	return s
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
