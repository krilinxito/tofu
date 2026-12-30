package session

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/usage"
)

// scanEvery limits how often one agent's transcripts are read when nothing
// else asks for it: agents report several times a second.
const scanEvery = 2 * time.Second

// ledger holds the usage rows a measurement loaded, and which changed.
type ledger struct {
	rows  map[usage.Key]*store.Usage
	dirty map[usage.Key]bool
}

func (r *Registry) row(ctx context.Context, l *ledger, k usage.Key) (*store.Usage, error) {
	if u, ok := l.rows[k]; ok {
		return u, nil
	}
	rows, err := r.d.Store.AgentUsage(ctx, k.Agent)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		x := rows[i]
		l.rows[usage.Key{Agent: x.AgentID, Owner: x.Owner}] = &x
	}
	if _, ok := l.rows[k]; !ok {
		l.rows[k] = &store.Usage{AgentID: k.Agent, Owner: k.Owner}
	}
	return l.rows[k], nil
}

// loadQuota tells the tracker where each window stood before a restart.
func (r *Registry) loadQuota(ctx context.Context) error {
	if r.usage != nil {
		return nil
	}
	r.usage = usage.NewTracker()
	qs, err := r.d.Store.LatestQuota(ctx)
	if err != nil {
		return err
	}
	for _, q := range qs {
		r.usage.Know(q.Quota, time.Unix(q.At, 0))
	}
	return nil
}

// measure reads what agents did since last time and splits any rise of the
// account's quota among them, then applies their budgets. a is the agent
// that reported; quota is what it said about the account. Called with mu held.
func (r *Registry) measure(ctx context.Context, a store.Agent, quota []agent.Quota) error {
	if err := r.loadQuota(ctx); err != nil {
		return err
	}
	now := r.d.Now()
	if err := r.expireWindows(ctx, now); err != nil {
		return err
	}
	rise := false
	for _, q := range quota {
		if q.Resets > 0 && q.Resets < now.Unix()-600 {
			continue
		}
		rise = rise || r.usage.Changed(q, now)
	}
	agents := []store.Agent{a}
	if rise {
		// Everyone's work up to now belongs to this rise.
		live, err := r.d.Store.ListLiveAgents(ctx)
		if err != nil {
			return err
		}
		agents = live
	} else if now.Sub(r.scanned[a.ID]) < scanEvery {
		return nil
	}
	l := &ledger{rows: map[usage.Key]*store.Usage{}, dirty: map[usage.Key]bool{}}
	for _, x := range agents {
		if err := r.scan(ctx, l, x, now); err != nil {
			slog.Debug("usage", "agent", x.ID, "err", err)
		}
	}
	return r.split(ctx, l, quota, now)
}

// split applies readings of the account's windows: each rise goes to the
// work done since the last one. Work outside Tofu keeps its part.
func (r *Registry) split(ctx context.Context, l *ledger, quota []agent.Quota, now time.Time) error {
	for _, q := range quota {
		if q.Resets > 0 && q.Resets < now.Unix()-600 {
			continue
		}
		if !r.usage.Changed(q, now) {
			continue
		}
		shares, reset := r.usage.Read(q, now)
		if err := r.d.Store.AddQuota(ctx, q, now.Unix()); err != nil {
			return err
		}
		if reset {
			if err := r.resetWindow(ctx, l, q.Pool, q.Window); err != nil {
				return err
			}
		}
		for k, v := range shares {
			if k.Agent == outsideAgent {
				continue
			}
			u, err := r.row(ctx, l, k)
			if err != nil {
				return err
			}
			if q.Window == agent.Window5h {
				u.Share5h += v
			} else {
				u.ShareWeek += v
			}
			l.dirty[k] = true
		}
	}
	return r.settle(ctx, l)
}

// expireWindows resets any subscription window whose reset time has already
// passed, so stopped agents unlock even before their next statusline report.
func (r *Registry) expireWindows(ctx context.Context, now time.Time) error {
	if err := r.loadQuota(ctx); err != nil {
		return err
	}
	expired := r.usage.Expire(now)
	if len(expired) == 0 {
		return nil
	}
	l := &ledger{rows: map[usage.Key]*store.Usage{}, dirty: map[usage.Key]bool{}}
	for _, q := range expired {
		if err := r.d.Store.AddQuota(ctx, q, now.Unix()); err != nil {
			return err
		}
		if err := r.resetWindow(ctx, l, q.Pool, q.Window); err != nil {
			return err
		}
	}
	return r.settle(ctx, l)
}

func (r *Registry) agentMatchesPool(a store.Agent, pool string) bool {
	if pool == "claude" {
		return a.Kind == "claude"
	}
	if a.Kind != "agy" {
		return false
	}
	model := a.Model
	if x, ok := r.running.Load(a.ID); ok {
		if m := x.(store.Running).Model; m != "" {
			model = m
		}
	}
	return model == "" || agent.AgyPool(model) == pool
}

// resetWindow clears the window share (and budget stop/warn state when no other
// window cap is still exceeded) of live agents in pool when a new subscription
// window begins.
func (r *Registry) resetWindow(ctx context.Context, l *ledger, pool, window string) error {
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return err
	}
	for _, a := range live {
		if !r.agentMatchesPool(a, pool) {
			continue
		}
		rows, err := r.d.Store.AgentUsage(ctx, a.ID)
		if err != nil {
			return err
		}
		var rem5h, remWeek float64
		for i := range rows {
			k := usage.Key{Agent: rows[i].AgentID, Owner: rows[i].Owner}
			u, err := r.row(ctx, l, k)
			if err != nil {
				return err
			}
			if window == agent.Window5h {
				if u.Share5h != 0 || u.Warned {
					u.Share5h, u.Warned = 0, false
					l.dirty[k] = true
				}
			} else if u.ShareWeek != 0 || u.Warned {
				u.ShareWeek, u.Warned = 0, false
				l.dirty[k] = true
			}
			rem5h += u.Share5h
			remWeek += u.ShareWeek
		}
		b := r.budgetOf(a)
		stillOverStop := (b.StopPct > 0 && rem5h >= b.StopPct) || (b.WeekStopPct > 0 && remWeek >= b.WeekStopPct)
		if !stillOverStop && (a.Stopped || a.Alert != "") {
			wasStopped := a.Stopped
			old := a
			a.Stopped, a.Alert = false, ""
			t, err := r.trackOf(ctx, a)
			if err != nil {
				return err
			}
			if err := r.saveObserved(ctx, old, a, t, false, true); err != nil {
				return err
			}
			if wasStopped {
				r.onProviderResetLocked(ctx, a)
			}
		}
	}
	return nil
}

// scanAgent reads one live agent's transcripts without a quota reading, so
// live turn tokens stay fresh while it works. Called with mu held.
func (r *Registry) scanAgent(ctx context.Context, a store.Agent, now time.Time) error {
	if err := r.loadQuota(ctx); err != nil {
		return err
	}
	l := &ledger{rows: map[usage.Key]*store.Usage{}, dirty: map[usage.Key]bool{}}
	if err := r.scan(ctx, l, a, now); err != nil {
		return err
	}
	if len(l.dirty) == 0 {
		return nil
	}
	return r.settle(ctx, l)
}

// settle stores what a measurement changed and checks those agents' budgets.
func (r *Registry) settle(ctx context.Context, l *ledger) error {
	touched := map[string]bool{}
	for k := range l.dirty {
		if err := r.d.Store.PutUsage(ctx, *l.rows[k]); err != nil {
			return err
		}
		touched[k.Agent] = true
	}
	for id := range touched {
		if err := r.checkBudget(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// scan reads the new part of an agent's transcripts and its subagents'.
func (r *Registry) scan(ctx context.Context, l *ledger, a store.Agent, now time.Time) error {
	r.scanned[a.ID] = now
	if (a.Kind != "claude" && a.Kind != "agy" && a.Runtime != settings.RuntimeACP) || a.Transcript == "" {
		return nil
	}
	type source struct{ owner, path string }
	srcs := []source{{"", a.Transcript}}
	subs, err := r.d.Store.ListSubagents(ctx, a.ID, recentSubagents)
	if err != nil {
		return err
	}
	for _, s := range subs {
		p := s.Transcript
		if a.Kind == "agy" {
			p = agent.AgySubTranscript(a.Transcript, s.ID)
		}
		if p != "" {
			srcs = append(srcs, source{s.ID, p})
		}
	}
	for _, s := range srcs {
		if r.d.Transcripts.Check(s.path) != nil {
			continue
		}
		k := usage.Key{Agent: a.ID, Owner: s.owner}
		u, err := r.row(ctx, l, k)
		if err != nil {
			return err
		}
		f := usage.File{Path: s.path, Offset: u.ReadTo, LastID: u.LastID, Last: u.Last}
		if u.Path != s.path {
			f = usage.File{Path: s.path} // a new conversation
		}
		calls, err := f.Read(a.Kind)
		if err != nil {
			return err
		}
		if f.Offset == u.ReadTo && f.Path == u.Path {
			continue
		}
		for _, c := range calls {
			at := c.At
			if at.IsZero() || at.After(now) {
				at = now
			}
			u.Tokens = u.Tokens.Add(c.Tokens)
			r.usage.Work(c.Pool, k, c.Tokens.Weight(), at)
		}
		u.Path, u.ReadTo, u.LastID, u.Last = f.Path, f.Offset, f.LastID, f.Last
		l.dirty[k] = true
	}
	return nil
}

// budgetOf is an agent's budget with the defaults filled in.
func (r *Registry) budgetOf(a store.Agent) store.Budget {
	b := store.Budget{}
	if r.d.Budget != nil {
		b = r.d.Budget()
	}
	for _, f := range []struct {
		dst *float64
		v   *float64
	}{
		{&b.WarnPct, a.WarnPct},
		{&b.StopPct, a.StopPct},
		{&b.SubWarnPct, a.SubWarnPct},
		{&b.WeekWarnPct, a.WeekWarnPct},
		{&b.WeekStopPct, a.WeekStopPct},
	} {
		if f.v != nil {
			*f.dst, b.Custom = *f.v, true
		}
	}
	return b
}

// checkBudget warns about an agent, or one of its subagents, past its
// warning, and stops an agent past its 5h or weekly budget: Esc once (or ACP
// cancel), then Tofu sends it nothing until the budget is raised. The terminal still works.
func (r *Registry) checkBudget(ctx context.Context, agentID string) error {
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if err != nil || a.EndedAt != 0 {
		return err
	}
	rows, err := r.d.Store.AgentUsage(ctx, agentID)
	if err != nil {
		return err
	}
	b := r.budgetOf(a)
	var total5h, totalWeek float64
	var lead *store.Usage
	for i := range rows {
		total5h += rows[i].Share5h
		totalWeek += rows[i].ShareWeek
		if rows[i].Owner == "" {
			lead = &rows[i]
		}
	}
	if lead == nil {
		lead = &store.Usage{AgentID: agentID}
	}
	old := a
	justStopped := false
	stopReason := ""
	over5hStop := b.StopPct > 0 && total5h >= b.StopPct
	overWeekStop := b.WeekStopPct > 0 && totalWeek >= b.WeekStopPct
	if (over5hStop || overWeekStop) && !a.Stopped {
		a.Stopped = true
		justStopped = true
		if over5hStop {
			stopReason = fmt.Sprintf("5h budget %.0f%% reached", b.StopPct)
		} else {
			stopReason = fmt.Sprintf("weekly budget %.0f%% reached", b.WeekStopPct)
		}
		if a.State == StateWorking || a.State == StateNeedsInput {
			if a.Runtime == settings.RuntimeACP {
				if err := r.cancelACP(ctx, a); err != nil {
					slog.Warn("stopping an acp agent at its budget", "agent", a.ID, "err", err)
				}
			} else if err := r.d.Mux.SendKeys(ctx, a.MuxSession, "Escape"); err != nil {
				slog.Warn("stopping an agent at its budget", "agent", a.ID, "err", err)
			}
		}
	}
	over5hWarn := b.WarnPct > 0 && total5h >= b.WarnPct
	overWeekWarn := b.WeekWarnPct > 0 && totalWeek >= b.WeekWarnPct
	if (over5hWarn || overWeekWarn) && !lead.Warned && !a.Stopped {
		lead.Warned, a.Alert = true, "warn"
		if err := r.d.Store.PutUsage(ctx, *lead); err != nil {
			return err
		}
	}
	for i := range rows {
		u := &rows[i]
		if u.Owner != "" && b.SubWarnPct > 0 && u.Share5h >= b.SubWarnPct && !u.Warned {
			u.Warned = true
			if a.Alert == "" {
				a.Alert = "sub"
			}
			if err := r.d.Store.PutUsage(ctx, *u); err != nil {
				return err
			}
		}
	}
	t, err := r.trackOf(ctx, a)
	if err != nil {
		return err
	}
	if err := r.saveObserved(ctx, old, a, t, false, true); err != nil {
		return err
	}
	if justStopped {
		if !r.maybeAutoRelayLocked(ctx, a, "quota", stopReason) {
			r.onProviderPausedLocked(ctx, a, stopReason)
		}
	}
	return nil
}

// BudgetPatch changes an agent's task, budget, or live ACP config; nil fields stay.
type BudgetPatch struct {
	Task        *string  `json:"task"`
	WarnPct     *float64 `json:"warn_pct"`
	StopPct     *float64 `json:"stop_pct"`
	SubWarnPct  *float64 `json:"sub_warn_pct"`
	WeekWarnPct *float64 `json:"week_warn_pct"`
	WeekStopPct *float64 `json:"week_stop_pct"`
	Default     bool     `json:"default"` // go back to the default budget first
	Model       *string  `json:"model,omitempty"`
	Effort      *string  `json:"effort,omitempty"`
	Mode        *string  `json:"mode,omitempty"`
}

// SetBudget changes an agent's budget while it runs. Raising it past what
// the agent used lets Tofu send it messages again.
func (r *Registry) SetBudget(ctx context.Context, sessionRef, agentRef string, p BudgetPatch) (store.Agent, error) {
	for _, v := range []*float64{p.WarnPct, p.StopPct, p.SubWarnPct, p.WeekWarnPct, p.WeekStopPct} {
		if v != nil && (*v < 0 || *v > 1000 || *v != *v) {
			return store.Agent{}, fmt.Errorf("%w: a budget is a percentage from 0 to 1000", errs.BadRequest)
		}
	}
	if p.Task != nil && len(*p.Task) > maxTask {
		return store.Agent{}, fmt.Errorf("%w: the task is too long", errs.BadRequest)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, err
	}
	old := a
	if p.Default {
		a.WarnPct, a.StopPct, a.SubWarnPct, a.WeekWarnPct, a.WeekStopPct = nil, nil, nil, nil, nil
	}
	if p.Task != nil {
		a.Task = *p.Task
	}
	if p.Model != nil || p.Effort != nil || p.Mode != nil {
		if a.EndedAt != 0 {
			return a, fmt.Errorf("%w: cannot change model or mode of an ended agent", errs.Conflict)
		}
		if a.Runtime != settings.RuntimeACP {
			return a, fmt.Errorf("%w: live model/mode switching requires ACP runtime", errs.BadRequest)
		}
		if err := r.setACPConfigLocked(ctx, &a, p.Model, p.Effort, p.Mode); err != nil {
			return a, err
		}
	}
	for _, f := range []struct{ dst, v **float64 }{
		{&a.WarnPct, &p.WarnPct},
		{&a.StopPct, &p.StopPct},
		{&a.SubWarnPct, &p.SubWarnPct},
		{&a.WeekWarnPct, &p.WeekWarnPct},
		{&a.WeekStopPct, &p.WeekStopPct},
	} {
		if *f.v != nil {
			*f.dst = *f.v
		}
	}
	rows, err := r.d.Store.AgentUsage(ctx, a.ID)
	if err != nil {
		return a, err
	}
	b := r.budgetOf(a)
	var total5h, totalWeek float64
	for _, u := range rows {
		total5h += u.Share5h
		totalWeek += u.ShareWeek
	}
	if a.Stopped && (b.StopPct == 0 || total5h < b.StopPct) && (b.WeekStopPct == 0 || totalWeek < b.WeekStopPct) {
		a.Stopped = false
	}
	for _, u := range rows {
		// Raised past what was used: it may warn again later.
		over := (b.WarnPct > 0 && total5h >= b.WarnPct) || (b.WeekWarnPct > 0 && totalWeek >= b.WeekWarnPct)
		if u.Owner != "" {
			over = b.SubWarnPct > 0 && u.Share5h >= b.SubWarnPct
		}
		if u.Warned && !over {
			u.Warned = false
			if err := r.d.Store.PutUsage(ctx, u); err != nil {
				return a, err
			}
		}
	}
	if a.EndedAt != 0 {
		if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
			return a, err
		}
		r.publish(ctx, EventUpdated, a.SessionID)
		return r.fill(ctx, a)
	}
	t, err := r.trackOf(ctx, a)
	if err != nil {
		return a, err
	}
	if err := r.saveObserved(ctx, old, a, t, false, true); err != nil {
		return a, err
	}
	if err := r.checkBudget(ctx, a.ID); err != nil { // it may have been lowered
		return a, err
	}
	a, err = r.d.Store.GetAgent(ctx, a.ID)
	if err != nil {
		return a, err
	}
	return r.fill(ctx, a)
}

// maxTask bounds a task's text.
const maxTask = 16 << 10

// fill adds what a view shows besides the stored agent: subagents, usage
// and budget.
func (r *Registry) fill(ctx context.Context, a store.Agent) (store.Agent, error) {
	var err error
	if a.Subagents, err = r.d.Store.ListSubagents(ctx, a.ID, recentSubagents); err != nil {
		return a, err
	}
	a.Resumable = resumable(a)
	a.Budget = r.budgetOf(a)
	if m, ok := r.agentModes.Load(a.ID); ok {
		a.Mode = m.(string)
	} else if a.Mode != "" {
		r.agentModes.Store(a.ID, a.Mode)
	}
	rows, err := r.d.Store.AgentUsage(ctx, a.ID)
	if err != nil {
		return a, err
	}
	byOwner := map[string]store.Usage{}
	for _, u := range rows {
		a.Usage = a.Usage.Add(u.Use)
		byOwner[u.Owner] = u
	}
	a.Context = r.contextOf(a, byOwner[""], false)
	if a.Runtime == settings.RuntimeACP && a.EndedAt == 0 {
		if s := r.acpSessions[a.ID]; s != nil {
			s.mu.Lock()
			if s.ctxUsed > 0 {
				sz := s.ctxSize
				if sz <= 0 {
					sz = usualWindow[a.Kind]
				}
				if sz < s.ctxUsed {
					sz = max(1_000_000, s.ctxUsed)
				}
				a.Context = &store.Context{Used: s.ctxUsed, Size: sz}
			}
			if len(s.commands) > 0 {
				a.AvailableCommands = append([]store.AgentCommand(nil), s.commands...)
			}
			s.mu.Unlock()
		}
	}
	if x, ok := r.running.Load(a.ID); ok && a.EndedAt == 0 {
		run := x.(store.Running)
		a.Running = &run
	}
	if a.EndedAt == 0 && a.State == StateWorking {
		if x, ok := r.waitingCmd.Load(a.ID); ok {
			a.WaitingCmd = x.(string)
		}
	}
	if a.EndedAt == 0 && (a.State == StateWorking || a.State == StateNeedsInput) {
		if x, ok := r.turnBase.Load(a.ID); ok {
			d := a.Usage.Tokens.Sub(x.(agent.Tokens))
			d.Input = max(0, d.Input)
			d.Output = max(0, d.Output)
			d.CacheRead = max(0, d.CacheRead)
			d.CacheWrite = max(0, d.CacheWrite)
			if d.Total() > 0 {
				a.TurnTokens = &d
			}
		}
	}
	for i := range a.Subagents {
		if u, ok := byOwner[a.Subagents[i].ID]; ok {
			a.Subagents[i].Usage = &u.Use
			a.Subagents[i].Context = r.contextOf(a, u, true)
		}
	}
	return a, nil
}

// Usual context windows, when the agent hasn't reported its own.
var usualWindow = map[string]int64{"claude": 200_000, "agy": 1_048_576}

// contextOf is how full the context window was at an owner's last call
// (nil before its first). Subagents may run on another model than their
// agent, so their window is a guess from the agent's.
func (r *Registry) contextOf(a store.Agent, u store.Usage, sub bool) *store.Context {
	used := u.Last.Input + u.Last.CacheRead + u.Last.CacheWrite
	if used <= 0 {
		return nil
	}
	c := &store.Context{Used: used, Size: usualWindow[a.Kind], Guessed: true}
	if w, ok := r.windows.Load(a.ID); ok {
		c.Size, c.Guessed = w.(int64), sub
	}
	if c.Size < used { // it held more than the usual window: a long-context model
		c.Size, c.Guessed = max(1_000_000, used), true
	}
	return c
}

// refused is the error for sending anything to a stopped agent.
func refused(a store.Agent) error {
	if !a.Stopped {
		return nil
	}
	return fmt.Errorf("%w: this agent reached its budget; raise it to send it anything", errs.Conflict)
}

// Report is what the usage view and `tofu usage` show.
type Report struct {
	Windows []store.QuotaReading `json:"windows"` // the account's, newest reading of each
	Running []RunningTask        `json:"running"`
	Past    []store.PastTask     `json:"past"`
	Self    string               `json:"self,omitempty"` // the agent that asked, if one did
	Budget  store.Budget         `json:"budget"`         // the defaults
}

// RunningTask is a live agent with what it used.
type RunningTask struct {
	Session string      `json:"session"`
	Project string      `json:"project"`
	Title   string      `json:"title"` // its task, or the session's title
	Agent   store.Agent `json:"agent"`
}

// pastDays is how far back past tasks go.
const pastDays = 30

// Usage reports the account's windows, the running agents and the tasks of
// the last month. With an agent (`tofu usage` run by one), past tasks are
// those of its own project.
func (r *Registry) Usage(ctx context.Context, project, agentID string) (Report, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.expireWindows(ctx, r.d.Now()); err != nil {
		return Report{}, err
	}
	out := Report{Running: []RunningTask{}, Windows: []store.QuotaReading{}}
	if r.d.Budget != nil {
		out.Budget = r.d.Budget()
	}
	var err error
	if out.Windows, err = r.d.Store.LatestQuota(ctx); err != nil {
		return out, err
	}
	if out.Windows == nil {
		out.Windows = []store.QuotaReading{}
	}
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return out, err
	}
	for _, a := range live {
		x, err := r.d.Store.GetSession(ctx, a.SessionID)
		if err != nil {
			return out, err
		}
		if a.ID == agentID {
			out.Self, project = a.ID, x.ProjectID
		}
		if a, err = r.fill(ctx, a); err != nil {
			return out, err
		}
		title := a.Task
		if title == "" {
			title = x.Title
		}
		out.Running = append(out.Running, RunningTask{Session: x.ID, Project: x.ProjectID, Title: title, Agent: a})
	}
	if agentID != "" && out.Self == "" {
		return out, fmt.Errorf("%w: agent %s isn't running", errs.NotFound, agentID)
	}
	out.Past, err = r.d.Store.PastTasks(ctx, project, r.d.Now().AddDate(0, 0, -pastDays).Unix(), 20)
	return out, err
}

// Audit runs the deterministic zero-token efficiency & loop-hotspot audit over
// the last `days` days (default 30, clamped to 1..3650) for `project` ("" = all).
func (r *Registry) Audit(ctx context.Context, project string, days int) (usage.AuditReport, error) {
	if days <= 0 {
		days = 30
	}
	if days > 3650 {
		days = 3650
	}
	since := r.d.Now().AddDate(0, 0, -days).Unix()
	agentRows, handoffRows, err := r.d.Store.AuditData(ctx, project, since)
	if err != nil {
		return usage.AuditReport{}, err
	}
	agents := make([]usage.AuditAgent, 0, len(agentRows))
	for _, a := range agentRows {
		agents = append(agents, usage.AuditAgent{
			AgentID:   a.AgentID,
			SessionID: a.SessionID,
			Project:   a.ProjectID,
			Title:     a.Title,
			Kind:      a.Kind,
			Model:     a.Model,
			Effort:    a.Effort,
			Role:      a.Role,
			Task:      a.Task,
			CreatedAt: a.CreatedAt,
			EndedAt:   a.EndedAt,
			Stopped:   a.Stopped,
			Tokens:    a.Tokens,
			Share5h:   a.Share5h,
			ShareWeek: a.ShareWeek,
		})
	}
	handoffs := make([]usage.AuditHandoff, 0, len(handoffRows))
	for _, h := range handoffRows {
		handoffs = append(handoffs, usage.AuditHandoff{
			ID:         h.ID,
			SessionID:  h.SessionID,
			Project:    h.ProjectID,
			Title:      h.Title,
			ByRole:     h.ByRole,
			ToAgent:    h.ToAgent,
			Role:       h.Role,
			Kind:       h.Kind,
			State:      h.State,
			Reason:     h.Reason,
			At:         h.At,
			DoneAt:     h.DoneAt,
			Files:      h.Files,
			Tokens:     h.Tokens,
			GateAlerts: h.GateAlerts,
		})
	}
	return usage.Audit(usage.AuditInput{
		Days:     days,
		Project:  project,
		Agents:   agents,
		Handoffs: handoffs,
	}), nil
}
