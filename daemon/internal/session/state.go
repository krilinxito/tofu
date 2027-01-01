package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	// recentSubagents is how many finished subagents a session still shows.
	recentSubagents = 6
	// authGrace hides the sign-in step agy goes through on every start.
	authGrace = 15 * time.Second
	// startWatch is how long after starting an agent's screen is checked for
	// a dialog; nothing is reported before its first hook.
	startWatch = 2 * time.Minute
	// lateNotice is how long after an answer Claude's notice about the same
	// question can still arrive: it sends it some 6 s after asking.
	lateNotice = 10 * time.Second
	// eventDays is how long state changes are kept (DESIGN §10.2).
	eventDays = 30
)

// track is what the registry remembers about a live agent between reports.
// It is rebuilt from the stored state after a daemon restart.
type track struct {
	base     string          // state without open waits and running subagents
	waits    map[wait]bool   // what the agent is blocked on
	running  map[string]bool // subagents that haven't stopped
	cmd      string          // running command/tool label while not spending tokens
	marker   float64         // last progress marker
	last     time.Time       // newest turn change applied
	authAt   time.Time       // when agy started signing in, if it hasn't finished
	closed   bool            // its conversation ended; the next one replaces it
	answered time.Time       // when the user last answered a dialog in Tofu
}

// turnChange are the events that decide whether an older report is outdated.
var turnChange = map[agent.Type]bool{
	agent.Prompted: true, agent.TurnDone: true, agent.Interrupted: true, agent.Failed: true, agent.Snapshot: true,
}

// wait is one open question to the user. Subagents can have their own.
type wait struct{ owner, key string }

func (r *Registry) trackOf(ctx context.Context, a store.Agent) (*track, error) {
	if t, ok := r.tracks[a.ID]; ok {
		return t, nil
	}
	t := &track{base: a.State, waits: map[wait]bool{}, running: map[string]bool{}}
	if a.State == StateOverLimit {
		t.base = StateIdle // Tofu sent it Esc when it stopped it
	}
	if a.State == StateNeedsInput {
		t.base, t.waits[wait{}] = StateWorking, true
	}
	subs, err := r.d.Store.ListSubagents(ctx, a.ID, 0)
	if err != nil {
		return nil, err
	}
	for _, s := range subs {
		t.running[s.ID] = true
	}
	r.tracks[a.ID] = t
	return t, nil
}

// state combines the parts (DESIGN §10.1): an open question wins, and an
// agent that finished its turn but still has subagents running is working.
func (t *track) state() string {
	switch {
	case len(t.waits) > 0:
		return StateNeedsInput
	case t.base == StateIdle && len(t.running) > 0:
		return StateWorking
	}
	return t.base
}

func (t *track) resolve(owner, key string) {
	for w := range t.waits {
		// An unnamed wait (a late Notification) ends with whatever comes next.
		// Nothing reports that a subagent was refused a permission, so for
		// those any later tool call means it moved on.
		if w == (wait{}) || key == "" || w == (wait{owner, key}) || (owner != "" && w.owner == owner) {
			delete(t.waits, w)
		}
	}
}

func (t *track) resolveOwner(owner string) {
	for w := range t.waits {
		if w.owner == owner {
			delete(t.waits, w)
		}
	}
}

// Observe applies what an agent of the given kind reported at time `at`.
// Reports that don't belong to the agent are ignored.
func (r *Registry) Observe(ctx context.Context, agentID, kind string, at time.Time, b agent.Batch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: agent %s", errs.NotFound, agentID)
	} else if err != nil {
		return err
	}
	if a.EndedAt != 0 || a.Kind != kind || (b.Conversation == "" && len(b.Events) == 0) {
		return nil
	}
	t, err := r.trackOf(ctx, a)
	if err != nil {
		return err
	}
	old, wasClosed := a, t.closed
	if !r.link(&a, t, b) {
		return nil
	}
	if b.Window > 0 {
		r.windows.Store(a.ID, b.Window)
	}
	if b.Model != "" || b.Effort != "" {
		r.running.Store(a.ID, store.Running{Model: clip(b.Model, 60), Effort: clip(b.Effort, 20)})
	}
	if old.Conversation == "" && a.Conversation != "" {
		_ = r.d.Store.BackfillCheckpointConversation(ctx, a.ID, a.Conversation)
	}
	if a.Conversation != old.Conversation && old.Conversation != "" {
		// A new conversation starts clean.
		*t = track{base: StateIdle, waits: map[wait]bool{}, running: map[string]bool{}, last: t.last}
		if err := r.d.Store.EndSubagents(ctx, a.ID, r.d.Now().Unix()); err != nil {
			return err
		}
		a.Attention = false
		// agy only reports its new conversation with the first message in it,
		// which may be the one that told it its role.
		if at, ok := r.told.LoadAndDelete(a.ID); !ok || r.d.Now().Sub(at.(time.Time)) > justTold {
			if err := r.forgetsRole(ctx, a); err != nil {
				return err
			}
		}
	} else if wasClosed && b.Switch {
		t.closed = false
	}
	subsChanged := false
	prevCmd := t.cmd
	bgChanged := a.Conversation != old.Conversation && r.setBackground(a.ID, nil)
	for _, e := range b.Events {
		// Hooks run in parallel, so a report can arrive after a newer one.
		// Subagents are tracked regardless; states only move forward.
		stale := at.Before(t.last)
		if !stale && turnChange[e.Type] {
			t.last = at
		}
		ch, err := r.applySubs(ctx, a.ID, t, e)
		if err != nil {
			return err
		}
		subsChanged = subsChanged || ch
		if !stale {
			r.applyState(&a, t, e, old.State)
			if e.Type == agent.TurnDone && r.setBackground(a.ID, e.Background) {
				bgChanged = true
			}
		}
	}
	cmdNow := ""
	if t.state() == StateWorking && len(t.running) == 0 {
		cmdNow = t.cmd
	}
	cmdChanged := cmdNow != prevCmd
	if cmdNow != "" {
		r.waitingCmd.Store(a.ID, cmdNow)
	} else {
		r.waitingCmd.Delete(a.ID)
	}
	r.syncTurnBase(ctx, a.ID, old.State, t.state())
	if err := r.saveObserved(ctx, old, a, t, subsChanged || cmdChanged || bgChanged, false); err != nil {
		return err
	}
	if err := r.measure(ctx, a, b.Quota); err != nil {
		slog.Warn("usage", "agent", a.ID, "err", err)
	}
	return nil
}

// link keeps the agent tied to its own conversation. It returns false for
// reports from another one: an agent started inside this agent's shell
// inherits its TOFU_AGENT_ID.
func (r *Registry) link(a *store.Agent, t *track, b agent.Batch) bool {
	if b.Conversation == "" {
		return true
	}
	if a.Conversation != b.Conversation {
		if a.Conversation != "" && !b.Switch && !t.closed {
			return false
		}
		a.Conversation, a.Transcript = b.Conversation, ""
	}
	if b.Transcript != "" {
		a.Transcript = b.Transcript
	}
	return true
}

// applyState updates the agent's state from one event. prev is the state the
// user saw before this report.
func (r *Registry) applyState(a *store.Agent, t *track, e agent.Event, prev string) {
	switch e.Type {
	case agent.Registered:
		if t.base == StateStarting {
			t.base = StateIdle
		}
	case agent.Prompted:
		t.base, a.Attention, t.cmd = StateWorking, false, ""
		t.resolveOwner("")
	case agent.Busy:
		// A Stop hook (a goal, a gate) can make Claude go on after its turn
		// ended, and no new prompt says so: its next tool does.
		if t.base == StateIdle || t.base == StateError {
			t.base, a.Attention = StateWorking, false
		}
	case agent.ToolStarted:
		if e.Owner == "" {
			if e.Detail != "" {
				t.cmd = e.Detail
			} else {
				t.cmd = "command"
			}
		}
	case agent.Waiting:
		late := e.Key == "" && r.d.Now().Sub(t.answered) < lateNotice
		if e.Key != "" || (len(t.waits) == 0 && !late) {
			t.waits[wait{e.Owner, e.Key}] = true
		}
	case agent.Resolved:
		t.resolve(e.Owner, e.Key)
		if e.Owner == "" {
			t.cmd = ""
		}
	case agent.TurnDone:
		t.base, t.cmd = StateIdle, ""
		t.resolveOwner("")
		if t.state() == StateIdle && prev != StateIdle {
			a.Attention = true
		}
	case agent.Interrupted:
		t.base, t.cmd = StateIdle, ""
		t.resolveOwner("")
	case agent.IdleNotice:
		if t.base == StateWorking {
			t.base, t.cmd = StateIdle, ""
			t.resolveOwner("")
		}
	case agent.Failed:
		t.base, t.cmd = StateError, ""
		t.resolveOwner("")
	case agent.AuthNeeded:
		t.base = StateAuthRequired
	case agent.AuthDone:
		if t.base == StateAuthRequired {
			t.base = StateIdle
		}
	case agent.Activity:
		// The agent moves on once its question is answered. With subagents
		// running, progress may be someone else's, so wait for Resolved.
		if e.Marker > t.marker && len(t.running) == 0 {
			clear(t.waits)
		}
		t.marker = e.Marker
	case agent.SubStopped:
		t.resolveOwner(e.Owner)
	case agent.Snapshot:
		r.applySnapshot(a, t, e, prev)
	case agent.Closed:
		t.closed = true
	}
}

func (r *Registry) applySnapshot(a *store.Agent, t *track, e agent.Event, prev string) {
	if e.State != agent.StateAuth {
		t.authAt = time.Time{}
	}
	switch e.State {
	case agent.StateIdle:
		t.base, t.cmd = StateIdle, ""
	case agent.StateWorking:
		t.base, a.Attention = StateWorking, false
		if e.ToolUse {
			if t.cmd == "" {
				t.cmd = "command"
			}
		} else {
			t.cmd = ""
		}
	case agent.StateError:
		t.base, t.cmd = StateError, ""
	case agent.StateAuth:
		t.cmd = ""
		if t.base != StateStarting {
			t.base = StateAuthRequired
		} else if t.authAt.IsZero() {
			t.authAt = r.d.Now() // see settleAuth
		}
	}
	seen := t.waits[screenPrompt] && t.base == StateWorking // see watchScreen
	clear(t.waits)
	if seen {
		t.waits[screenPrompt] = true
	}
	if e.Confirm {
		t.waits[wait{}] = true
	}
	if t.state() == StateIdle && prev == StateWorking {
		a.Attention = true
	}
}

// applySubs updates the subagents an event talks about.
func (r *Registry) applySubs(ctx context.Context, agentID string, t *track, e agent.Event) (changed bool, err error) {
	put := func(s agent.Subagent) {
		if err != nil {
			return
		}
		var ch bool
		ch, err = r.putSub(ctx, agentID, t, s)
		changed = changed || ch
	}
	switch e.Type {
	case agent.SubStarted:
		put(e.Sub)
	case agent.SubStopped:
		// Unknown ones are the agent's internal helpers, not subagents.
		if t.running[e.Sub.ID] {
			put(e.Sub)
		}
	case agent.Snapshot:
		for _, s := range e.Subs {
			put(s)
		}
	case agent.TurnDone:
		still := map[string]bool{}
		for _, s := range e.Subs {
			still[s.ID] = true
			put(s)
		}
		for id := range t.running {
			if !still[id] {
				put(agent.Subagent{ID: id, Done: true})
			}
		}
	}
	return changed, err
}

// putSub stores what is new about a subagent, keeping what was known.
func (r *Registry) putSub(ctx context.Context, agentID string, t *track, s agent.Subagent) (bool, error) {
	now := r.d.Now().Unix()
	old, err := r.d.Store.GetSubagent(ctx, agentID, s.ID)
	if errors.Is(err, store.ErrNotFound) {
		old = store.Subagent{AgentID: agentID, ID: s.ID, State: StateWorking, StartedAt: now}
	} else if err != nil {
		return false, err
	}
	x := old
	x.Type, x.Transcript = either(s.Type, old.Type), either(s.Transcript, old.Transcript)
	x.Description = either(s.Description, old.Description)
	if s.Done {
		x.State = StateEnded
		if x.EndedAt == 0 {
			x.EndedAt = now
		}
		delete(t.running, s.ID)
	} else {
		x.State, x.EndedAt = StateWorking, 0
		t.running[s.ID] = true
	}
	if err == nil && x == old {
		return false, nil
	}
	return true, r.d.Store.PutSubagent(ctx, x)
}

func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// saveObserved stores and publishes an agent if a report changed it. Agents
// report several times a second, so unchanged ones must cost nothing.
// force says something else about the agent changed.
func (r *Registry) saveObserved(ctx context.Context, old, a store.Agent, t *track, subsChanged, force bool) error {
	now := r.d.Now().Unix()
	a.State = t.state()
	if a.Stopped && (a.State == StateIdle || a.State == StateWorking) {
		a.State = StateOverLimit // see checkBudget
	}
	moved := a.State != old.State
	if !moved && !subsChanged && !force && a.Attention == old.Attention && a.Conversation == old.Conversation && a.Transcript == old.Transcript {
		return nil
	}
	if moved {
		a.UpdatedAt = now
		if err := r.d.Store.AddEvent(ctx, a.ID, now, a.State); err != nil {
			return err
		}
	}
	if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
		return err
	}
	if moved && a.State == StateWorking {
		if err := r.touchSession(ctx, a.SessionID, now); err != nil {
			return err
		}
	}
	// Auto-resurface settled sessions when an agent needs input or finishes a new turn (ADR 0039).
	if (moved && a.State == StateNeedsInput) || (a.Attention && !old.Attention) {
		r.resurfaceSessionLocked(ctx, a.SessionID, false)
	}
	r.teamMoved(ctx, a)
	r.publish(ctx, EventUpdated, a.SessionID)
	r.giveTask(a)
	if moved && a.State == StateError {
		r.maybeAutoRelayLocked(ctx, a, "error", "agent stopped with an error")
	}
	return nil
}

// setBackground keeps what runs in the background of an agent whose turn
// ended. It says whether that changed.
func (r *Registry) setBackground(agentID string, tasks []string) bool {
	old, _ := r.background.Load(agentID)
	was, _ := old.([]string)
	if slices.Equal(was, tasks) {
		return false
	}
	if len(tasks) == 0 {
		r.background.Delete(agentID)
	} else {
		r.background.Store(agentID, tasks)
	}
	return true
}

// answered ends an agent's wait as soon as the user answered its dialog in
// Tofu. The agent only reports it when the tool it asked for is done, which
// can be minutes later: until then it would seem to still need the user.
func (r *Registry) answered(ctx context.Context, agentID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if err != nil || a.EndedAt != 0 {
		return
	}
	t, err := r.trackOf(ctx, a)
	if err != nil {
		return
	}
	old := a
	t.answered = r.d.Now()
	clear(t.waits)
	if err := r.saveObserved(ctx, old, a, t, false, false); err != nil {
		slog.Warn("saving an answer", "agent", agentID, "err", err)
	}
}

// giveTask types the task the user gave a new agent, as their first
// message, once the agent is ready for it. Called with mu held.
func (r *Registry) giveTask(a store.Agent) {
	task, ok := r.tasks[a.ID]
	if !ok || a.State != StateIdle {
		return
	}
	if a.Role != "" && a.Role != store.Orchestrator && r.isTeamPaused(context.Background(), a.SessionID) {
		return
	}
	if oldConv, clearing := r.clearing[a.ID]; clearing {
		if a.Conversation == oldConv {
			return
		}
		delete(r.clearing, a.ID)
	}
	delete(r.tasks, a.ID)
	r.dispatching[a.ID] = true
	go func() {
		bg := context.Background()
		err := r.inputInternal(bg, a.SessionID, a.ID, task, true, false)
		if err != nil {
			slog.Warn("giving an agent its task", "agent", a.ID, "err", err)
		}
		r.mu.Lock()
		delete(r.dispatching, a.ID)
		if cur, err2 := r.d.Store.GetAgent(bg, a.ID); err2 == nil {
			r.teamMoved(bg, cur)
		}
		r.mu.Unlock()
	}()
}

// touchSession moves a session to the top of the list.
func (r *Registry) touchSession(ctx context.Context, id string, now int64) error {
	x, err := r.d.Store.GetSession(ctx, id)
	if err != nil || x.UpdatedAt == now {
		return err
	}
	x.UpdatedAt = now
	return r.d.Store.UpdateSession(ctx, x)
}

// screenPrompt is the wait for a dialog only seen on the screen.
var screenPrompt = wait{"", "screen"}

// watchScreen notices dialogs no report announces: "do you trust this
// folder" on startup, and the questions agy asks with its ask_question tool
// (its statusline only says it is using a tool).
func (r *Registry) watchScreen(ctx context.Context, a store.Agent, t *track) {
	if a.Runtime == settings.RuntimeACP {
		delete(t.waits, screenPrompt)
		return
	}
	recent := r.d.Now().Unix()-a.UpdatedAt <= int64(startWatch/time.Second)
	starting := t.base == StateStarting && (recent || t.waits[screenPrompt])
	if !starting && !(a.Kind == "agy" && t.base == StateWorking) {
		delete(t.waits, screenPrompt)
		return
	}
	if p, open, err := r.prompt(ctx, a); err == nil && open {
		if starting && r.d.AutoTrustProjects != nil && r.d.AutoTrustProjects() && !r.autoTrusted[a.ID] {
			if idx, ok := agent.IsTrustFolderPrompt(p); ok && r.isInRegisteredProject(ctx, a.Cwd) {
				r.autoTrusted[a.ID] = true
				delete(t.waits, screenPrompt)
				go r.autoTrustConfirm(a, p.ID, idx)
				return
			}
		}
		t.waits[screenPrompt] = true
	} else if err == nil {
		delete(t.waits, screenPrompt)
	}
}

// isInRegisteredProject reports whether cwd is the root of, or strictly inside,
// a project explicitly registered in Tofu (including its .tofu/worktrees/*).
func (r *Registry) isInRegisteredProject(ctx context.Context, cwd string) bool {
	if strings.TrimSpace(cwd) == "" {
		return false
	}
	cwdClean := filepath.Clean(cwd)
	projects, err := r.d.Store.ListProjects(ctx)
	if err != nil {
		return false
	}
	for _, proj := range projects {
		if strings.TrimSpace(proj.Root) == "" {
			continue
		}
		rootClean := filepath.Clean(proj.Root)
		rel, err := filepath.Rel(rootClean, cwdClean)
		if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if _, err := files.Resolve(rootClean, filepath.ToSlash(rel)); err == nil {
			return true
		}
	}
	return false
}

func (r *Registry) autoTrustConfirm(a store.Agent, promptID string, optionIdx int) {
	bg, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := r.Answer(bg, a.SessionID, a.ID, Answer{ID: promptID, Option: optionIdx, steady: trustSteady}); err != nil {
		slog.Warn("auto-trust registered project folder failed", "agent", a.ID, "cwd", a.Cwd, "err", err)
		return
	}
	slog.Info("auto-trusted registered project folder", "agent", a.ID, "cwd", a.Cwd, "option", optionIdx)
}

// settleLocked handles what no report announces: some dialogs, agy
// stuck signing in, and subagent descriptions Claude writes just after
// starting them.
func (r *Registry) settleLocked(ctx context.Context, live []store.Agent) error {
	for _, a := range live {
		_, ok := r.tracks[a.ID]
		if !ok && a.State != StateStarting {
			continue
		}
		t, err := r.trackOf(ctx, a)
		if err != nil {
			return err
		}
		old := a
		// Agents without observe-only hooks (opencode, codex) move from
		// starting to idle shortly after launch so queued tasks are delivered.
		if (a.Kind == "opencode" || a.Kind == "codex") && t.base == StateStarting && r.d.Now().Unix()-a.UpdatedAt >= 2 {
			t.base = StateIdle
		}
		r.watchScreen(ctx, a, t)
		if !t.authAt.IsZero() && r.d.Now().Sub(t.authAt) > authGrace {
			t.base, t.authAt = StateAuthRequired, time.Time{}
		}
		named := false
		if a.Kind == "claude" && len(t.running) > 0 {
			subs, err := r.d.Store.ListSubagents(ctx, a.ID, 0)
			if err != nil {
				return err
			}
			for _, s := range subs {
				if s.Description != "" {
					continue
				}
				if s.Description = agent.ClaudeSubDescription(s.Transcript); s.Description != "" {
					named = true
					if err := r.d.Store.PutSubagent(ctx, s); err != nil {
						return err
					}
				}
			}
		}
		if err := r.saveObserved(ctx, old, a, t, named, false); err != nil {
			return err
		}
		if a.State == StateWorking && r.d.Now().Sub(r.scanned[a.ID]) >= scanEvery {
			if err := r.scanAgent(ctx, a, r.d.Now()); err != nil {
				slog.Debug("usage", "agent", a.ID, "err", err)
			}
		}
	}
	return nil
}

// syncTurnBase remembers the agent's cumulative tokens when a new turn starts,
// so fill() can report the tokens spent in the current turn.
func (r *Registry) syncTurnBase(ctx context.Context, agentID, prev, next string) {
	active := func(s string) bool { return s == StateWorking || s == StateNeedsInput }
	switch {
	case !active(prev) && active(next):
		var sum agent.Tokens
		if rows, err := r.d.Store.AgentUsage(ctx, agentID); err == nil {
			for _, u := range rows {
				sum = sum.Add(u.Tokens)
			}
		}
		r.turnBase.Store(agentID, sum)
	case !active(next):
		r.turnBase.Delete(agentID)
	}
}

// Seen clears the attention flag of a session's agents: the user has it open.
func (r *Registry) Seen(ctx context.Context, ref string) (View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return View{}, err
	}
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return View{}, err
	}
	changed := false
	now := r.d.Now().Unix()
	if x.SnoozedUntil > 0 && x.SnoozedUntil <= now {
		x.SnoozedUntil = 0
		if err := r.d.Store.UpdateSession(ctx, x); err != nil {
			return View{}, err
		}
		changed = true
	}
	for _, a := range agents {
		if a.Attention || a.Alert != "" {
			a.Attention, a.Alert, changed = false, "", true
			if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
				return View{}, err
			}
		}
	}
	if changed {
		r.publish(ctx, EventUpdated, x.ID)
	}
	return r.viewOf(ctx, x)
}
