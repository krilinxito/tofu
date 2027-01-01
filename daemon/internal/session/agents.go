package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// AddOpts is a new agent: its kind and, optionally, a task to start with,
// a worktree to work in (made if missing) and its own budget.
type AddOpts struct {
	Kind       string   `json:"kind"`
	Model      string   `json:"model,omitempty"`
	Effort     string   `json:"effort,omitempty"`
	Mode       string   `json:"mode,omitempty"` // agy only
	Role       string   `json:"-"`              // set by the team, never by the client
	Brief      string   `json:"-"`              // the role's brief, typed before Task (ADR 0025)
	Task             string   `json:"task,omitempty"`
	Worktree         string   `json:"worktree,omitempty"`
	ExistingCwd      string   `json:"-"` // reuse an existing directory/worktree (agent relay, ADR 0035)
	ExistingWorktree string   `json:"-"`
	ExistingBranch   string   `json:"-"`
	WarnPct          *float64 `json:"warn_pct,omitempty"`
	StopPct          *float64 `json:"stop_pct,omitempty"`
	SubWarnPct       *float64 `json:"sub_warn_pct,omitempty"`
	WeekWarnPct      *float64 `json:"week_warn_pct,omitempty"`
	WeekStopPct      *float64 `json:"week_stop_pct,omitempty"`
	AccountStopPct   *float64 `json:"account_stop_pct,omitempty"`
	StopTokens       *int64   `json:"stop_tokens,omitempty"`
	StopUSD          *float64 `json:"stop_usd,omitempty"`
}

func (o *AddOpts) check() error {
	o.Task = strings.TrimSpace(o.Task)
	if len(o.Task) > maxTask {
		return fmt.Errorf("%w: the task is too long", errs.BadRequest)
	}
	if o.Task != "" && o.Kind == "shell" {
		return fmt.Errorf("%w: a shell takes no task", errs.BadRequest)
	}
	if err := checkSpec(o.Kind, o.Model, o.Effort, o.Mode); err != nil {
		return err
	}
	o.Effort = specEffort(o.Kind, o.Model, o.Effort)
	for _, v := range []*float64{o.WarnPct, o.StopPct, o.SubWarnPct, o.WeekWarnPct, o.WeekStopPct, o.AccountStopPct} {
		if v != nil && !(*v >= 0 && *v <= 1000) {
			return fmt.Errorf("%w: a budget is a percentage from 0 to 1000", errs.BadRequest)
		}
	}
	return checkOwnTotals(o.StopTokens, o.StopUSD)
}

// AddAgent starts an agent in a session, reopening the session if it ended.
func (r *Registry) AddAgent(ctx context.Context, sessionRef string, o AddOpts) (store.Agent, error) {
	if err := r.checkKind(o.Kind); err != nil {
		return store.Agent{}, err
	}
	if err := o.check(); err != nil {
		return store.Agent{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.Agent{}, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return store.Agent{}, err
	}
	a, err := r.addAgentLocked(ctx, x, proj, o)
	if err != nil {
		// A session that only ever had this agent is not kept.
		if gone, e := r.forgetLocked(ctx, x.ID); e != nil || gone {
			return a, err
		}
	}
	r.publish(ctx, EventUpdated, x.ID)
	if err == nil {
		a, err = r.fill(ctx, a)
	}
	return a, err
}

func (r *Registry) addAgentLocked(ctx context.Context, x store.Session, proj store.Project, o AddOpts) (store.Agent, error) {
	now := r.d.Now()
	id, err := r.freshAgentID(ctx, proj.ID, now)
	if err != nil {
		return store.Agent{}, err
	}
	a := store.Agent{
		ID: id, SessionID: x.ID, Kind: o.Kind, State: StateStarting,
		MuxSession: MuxName(proj.ID, id), MuxWindow: WindowName(o.Kind, id), Cwd: proj.Root,
		Task: o.Task, WarnPct: o.WarnPct, StopPct: o.StopPct, SubWarnPct: o.SubWarnPct,
		WeekWarnPct: o.WeekWarnPct, WeekStopPct: o.WeekStopPct, AccountStopPct: o.AccountStopPct,
		StopTokens: o.StopTokens, StopUSD: o.StopUSD,
		Model: o.Model, Effort: o.Effort, Mode: o.Mode, Role: o.Role,
		CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}
	if o.ExistingCwd != "" {
		a.Cwd, a.Worktree, a.Branch = o.ExistingCwd, o.ExistingWorktree, o.ExistingBranch
	} else if o.Worktree != "" {
		w, err := project.AddWorktree(ctx, proj.Root, o.Worktree)
		if err != nil {
			return store.Agent{}, err
		}
		a.Cwd, a.Worktree, a.Branch = w.Path, w.Name, w.Branch
	}
	if err := r.d.Store.InsertAgent(ctx, a); err != nil {
		return a, err
	}
	if a.Task != "" {
		// Typed in once it is ready, see giveTask. The agent keeps only the
		// task as its own; a team role's brief goes before it.
		r.tasks[a.ID] = FirstMessage(store.Member{Brief: o.Brief}, a.Task)
	}
	if o.Mode != "" {
		r.agentModes.Store(a.ID, o.Mode)
	}
	nativeName := nativeRole(x, proj, o.Role, o.Kind, o.Model, o.Effort, o.Mode)
	if r.wantACP(o.Kind) {
		if acpAgent, err := r.startACPLocked(ctx, a, proj, o); err == nil {
			return acpAgent, nil
		} else {
			slog.Warn("acp start failed, falling back to pty", "kind", o.Kind, "agent", a.ID, "err", err)
		}
	}
	cmd, _ := r.commandFor(o.Kind)
	return r.startLocked(ctx, a, proj, cmd+flags(o.Kind, o.Model, o.Effort, o.Mode)+agentFlag(o.Kind, nativeName))
}

// nativeRole writes the agent file of a role that has one, and names it.
func nativeRole(x store.Session, proj store.Project, role, kind, model, effort, mode string) string {
	if x.Team == nil || role == "" {
		return ""
	}
	m, ok := x.Team.Member(role)
	if !ok || !m.NativeAgent {
		return ""
	}
	p, err := board.SyncNativeAgent(proj.Root, board.RoleFile{
		Slug: m.Role, Kind: kind, Model: model, Effort: effort, Mode: mode,
		Owns: m.Owns, Skills: m.Skills, Worktree: m.Worktree, Fresh: m.Fresh,
		NativeAgent: m.NativeAgent, Fallback: m.Fallback, Note: m.Note, Body: m.Context,
	})
	if err != nil || p == "" {
		return ""
	}
	return board.NativeAgentName(m.Role)
}

// startLocked runs an agent's command in its own multiplexer session.
func (r *Registry) startLocked(ctx context.Context, a store.Agent, proj store.Project, command string) (store.Agent, error) {
	env := map[string]string{
		"TOFU_SESSION_ID": a.SessionID, "TOFU_AGENT_ID": a.ID, "TOFU_DEVICE": r.d.Device,
		"TOFU_PROJECT": proj.ID, "TOFU_API": r.d.APIURL,
	}
	if a.Kind != "shell" { // a fresh key each start: only this process has it (ADR 0024, ADR 0029)
		key := newTeamKey()
		env["TOFU_TEAM_KEY"], a.TeamKey = key, hashKey(key)
	}
	pane, startErr := r.d.Mux.NewSession(ctx, mux.NewSessionOpts{
		Session: a.MuxSession, Window: a.MuxWindow, Cwd: a.Cwd, Command: command, Env: env,
	})
	if startErr != nil {
		a.State, a.EndedAt = StateError, r.d.Now().Unix()
	} else {
		a.MuxPane = pane.PaneID
		r.born[a.ID] = time.Now()
	}
	if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
		return a, err
	}
	if err := r.syncSessionLocked(ctx, a.SessionID); err != nil {
		return a, err
	}
	if startErr != nil {
		return a, fmt.Errorf("start %s in %s: %w", a.Kind, r.d.Mux.Name(), startErr)
	}
	return a, nil
}

// resumeFlag continues a conversation in each agent's CLI.
var resumeFlag = map[string]string{"claude": "--resume", "agy": "--conversation"}

// conversationID keeps ids, which come from hooks, safe on a command line.
var conversationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{7,63}$`)

// resumable reports whether an agent ended but its conversation can go on.
func resumable(a store.Agent) bool {
	if a.EndedAt == 0 {
		return false
	}
	if a.Runtime == settings.RuntimeACP {
		return a.Conversation != "" && a.Transcript != ""
	}
	return resumeFlag[a.Kind] != "" && conversationID.MatchString(a.Conversation) && a.Transcript != ""
}

// Resume starts an ended agent again with the conversation it had. It is
// the same agent: same id, same place in its session.
func (r *Registry) Resume(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, err
	}
	if a.EndedAt == 0 {
		return a, fmt.Errorf("%w: the agent is still running", errs.Conflict)
	}
	if !resumable(a) {
		return a, fmt.Errorf("%w: this agent has no conversation to resume", errs.Conflict)
	}
	if err := r.checkKind(a.Kind); err != nil {
		return a, err
	}
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return a, err
	}
	for _, o := range live {
		if o.Kind == a.Kind && o.Conversation == a.Conversation {
			return a, fmt.Errorf("%w: another agent already has this conversation open", errs.Conflict)
		}
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return a, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return a, err
	}
	delete(r.tracks, a.ID)
	r.background.Delete(a.ID)
	if err := r.forgetOldShares(ctx, &a); err != nil {
		return a, err
	}
	now := r.d.Now().Unix()
	a.State, a.EndedAt, a.UpdatedAt, a.Attention = StateStarting, 0, now, false
	mode := r.modeOf(ctx, a)
	a.Mode = mode
	if mode != "" {
		r.agentModes.Store(a.ID, mode)
	}
	if a.Runtime == settings.RuntimeACP || r.wantACP(a.Kind) {
		if resumed, rerr := r.resumeACPLocked(ctx, a, proj, mode); rerr == nil {
			err = r.touchSession(ctx, resumed.SessionID, now)
			r.publish(ctx, EventUpdated, resumed.SessionID)
			return resumed, err
		} else if a.Runtime == settings.RuntimeACP && resumeFlag[a.Kind] == "" {
			return a, rerr
		} else {
			slog.Warn("acp resume failed, falling back to pty", "kind", a.Kind, "agent", a.ID, "err", rerr)
		}
	}
	// A dead pane may have kept the multiplexer session around.
	if err := r.d.Mux.KillSession(ctx, a.MuxSession); err != nil && !errors.Is(err, mux.ErrNotFound) {
		return a, err
	}
	a.Runtime = settings.RuntimePTY
	cmd, _ := r.commandFor(a.Kind)
	a, err = r.startLocked(ctx, a, proj, cmd+flags(a.Kind, a.Model, a.Effort, mode)+" "+resumeFlag[a.Kind]+" "+a.Conversation+agentFlag(a.Kind, nativeRole(x, proj, a.Role, a.Kind, a.Model, a.Effort, mode)))
	if err == nil {
		err = r.touchSession(ctx, a.SessionID, now)
	}
	r.publish(ctx, EventUpdated, a.SessionID)
	return a, err
}

// RemoveWorktree takes away a worktree no running agent works in.
func (r *Registry) RemoveWorktree(ctx context.Context, projectID, name string, force bool) error {
	r.mu.Lock()
	proj, err := r.d.Store.GetProject(ctx, projectID)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	for _, a := range live {
		x, err := r.d.Store.GetSession(ctx, a.SessionID)
		if err != nil {
			r.mu.Unlock()
			return err
		}
		if x.ProjectID == proj.ID && a.Worktree == name {
			r.mu.Unlock()
			return fmt.Errorf("%w: an agent is still working in this worktree", errs.Conflict)
		}
	}
	r.mu.Unlock()
	// Release idle OpenCode ACP directory handles on Windows before removing the folder.
	r.releaseIdleACPDriver("opencode")
	return project.RemoveWorktree(ctx, proj.Root, name, force)
}

// freshAgentID returns a ULID whose multiplexer name has never been used.
func (r *Registry) freshAgentID(ctx context.Context, project string, now time.Time) (string, error) {
	for i := 0; i < 8; i++ {
		id := NewULID(now)
		if _, err := r.d.Store.FindAgentByMux(ctx, MuxName(project, id)); errors.Is(err, store.ErrNotFound) {
			return id, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("could not allocate a unique agent id")
}

// Agent resolves an agent of a session by full ULID or 6-char short id.
func (r *Registry) Agent(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.Agent{}, err
	}
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return store.Agent{}, err
	}
	for _, a := range agents {
		if strings.EqualFold(a.ID, agentRef) || (len(agentRef) == 6 && Short(a.ID) == strings.ToLower(agentRef)) {
			return a, nil
		}
	}
	return store.Agent{}, fmt.Errorf("%w: agent %s in session %s", errs.NotFound, agentRef, sessionRef)
}

// AgentView is Agent as the API shows it: with its subagents, usage and
// budget filled in, like in a session's view.
func (r *Registry) AgentView(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, err
	}
	return r.fill(ctx, a)
}

// liveAgent is Agent, but fails with Conflict if the agent has ended.
func (r *Registry) liveAgent(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, err
	}
	if a.EndedAt != 0 {
		return a, fmt.Errorf("%w: agent has ended", errs.Conflict)
	}
	return a, nil
}

// KillAgent ends one agent's multiplexer session.
func (r *Registry) KillAgent(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil || a.EndedAt != 0 {
		return a, err
	}
	if err := r.killAgentLocked(ctx, a); err != nil {
		return a, err
	}
	a, err = r.d.Store.GetAgent(ctx, a.ID)
	if err != nil {
		return a, err
	}
	// It was the last one, and nothing happened in the session.
	if gone, err := r.forgetLocked(ctx, a.SessionID); err != nil || gone {
		return a, err
	}
	r.publish(ctx, EventUpdated, a.SessionID)
	return a, nil
}

func (r *Registry) killAgentLocked(ctx context.Context, a store.Agent) error {
	if a.Runtime == settings.RuntimeACP {
		r.killACPLocked(ctx, a)
	} else if err := r.d.Mux.KillSession(ctx, a.MuxSession); err != nil && !errors.Is(err, mux.ErrNotFound) {
		return err
	}
	if err := r.endAgent(ctx, &a); err != nil {
		return err
	}
	return r.syncSessionLocked(ctx, a.SessionID)
}

// endAgent records that an agent's process is gone, and its subagents with it.
func (r *Registry) endAgent(ctx context.Context, a *store.Agent) error {
	now := r.d.Now().Unix()
	a.State, a.EndedAt, a.UpdatedAt, a.MuxPane, a.Attention = StateEnded, now, now, "", false
	delete(r.tracks, a.ID)
	r.background.Delete(a.ID)
	delete(r.tasks, a.ID)
	delete(r.dispatching, a.ID)
	delete(r.clearing, a.ID)
	delete(r.autoTrusted, a.ID)
	r.agentModes.Delete(a.ID)
	r.cancelTeamReqForAgentLocked(a.SessionID, a.ID)
	if err := r.d.Store.EndSubagents(ctx, a.ID, now); err != nil {
		return err
	}
	if err := r.d.Store.UpdateAgent(ctx, *a); err != nil {
		return err
	}
	// Immediately settle any open handoffs targeting this ended agent and wake WaitMany.
	r.teamMoved(ctx, *a)
	delete(r.crashed, a.ID)
	r.told.Delete(a.ID)
	r.quiet.Delete(a.ID)
	return nil
}

// AllowedKeys are the key names the keys endpoint accepts.
var AllowedKeys = map[string]bool{
	"Enter": true, "Escape": true, "Tab": true, "BTab": true, "BSpace": true, "DC": true, "Space": true,
	"Up": true, "Down": true, "Left": true, "Right": true, "Home": true, "End": true, "PPage": true, "NPage": true,
	"C-c": true, "C-d": true, "C-z": true, "C-l": true, "C-r": true, "C-o": true, "C-t": true,
	"y": true, "n": true, "1": true, "2": true, "3": true,
}

func (r *Registry) Keys(ctx context.Context, sessionRef, agentRef string, keys []string) error {
	if len(keys) == 0 {
		return fmt.Errorf("%w: no keys", errs.BadRequest)
	}
	for _, k := range keys {
		if !AllowedKeys[k] {
			return fmt.Errorf("%w: key %q is not allowed", errs.BadRequest, k)
		}
	}
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k != "Escape" && k != "C-c" {
			if err := r.refused(ctx, a); err != nil {
				return err
			}
		}
	}
	if a.Runtime == settings.RuntimeACP {
		for _, k := range keys {
			if k == "Escape" || k == "C-c" {
				return r.cancelACP(ctx, a)
			}
		}
		return nil
	}
	return r.d.Mux.SendKeys(ctx, a.MuxSession, keys...)
}

func (r *Registry) Screen(ctx context.Context, sessionRef, agentRef string, lines int) (string, error) {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return "", err
	}
	if a.Runtime == settings.RuntimeACP {
		return "", nil
	}
	return r.d.Mux.Capture(ctx, a.MuxSession, lines)
}

// AttachCommand returns the argv for a PTY client of a live agent.
func (r *Registry) AttachCommand(ctx context.Context, sessionRef, agentRef string) (store.Agent, []string, error) {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, nil, err
	}
	if a.Runtime == settings.RuntimeACP {
		return a, nil, fmt.Errorf("%w: this agent runs in ACP mode without a terminal", errs.BadRequest)
	}
	return a, r.d.Mux.AttachCommand(a.MuxSession), nil
}
