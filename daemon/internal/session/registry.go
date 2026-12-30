// Package session keeps the registry of sessions and their agents
// (DESIGN §10.0): it starts agents in the multiplexer and keeps SQLite in
// step with what the multiplexer has.
package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
	"github.com/krilinxito/tofu/daemon/internal/usage"
)

// Agent states (DESIGN §10.1), driven by what agents report (state.go).
const (
	StateStarting     = "starting"
	StateIdle         = "idle"
	StateWorking      = "working"
	StateNeedsInput   = "needs_input"
	StateError        = "error"
	StateAuthRequired = "auth_required"
	StateOverLimit    = "over_limit"
	StateEnded        = "ended"
	// StateEmpty is a live session that has no agents yet.
	StateEmpty = "empty"
)

// urgency orders states for a session's summary state (most urgent first).
var urgency = []string{StateNeedsInput, StateError, StateAuthRequired, StateOverLimit, StateWorking, StateIdle, StateStarting}

// Deps configures a Registry.
type Deps struct {
	Store  *store.Store
	Mux    mux.Backend
	Device string
	Tags   []string // this daemon's device tags from config, matched against Member.Device
	APIURL string
	// Commands maps an enabled agent kind to its launch command
	// ("" = the pane's default shell).
	Commands map[string]string
	// DynamicCommands optionally resolves the currently installed & enabled
	// agent command map on demand (taking precedence over static Commands).
	DynamicCommands func() map[string]string
	Now             func() time.Time
	// Transcripts are the folders agents' conversation logs may be read from.
	Transcripts transcript.Dirs
	// Budget is the default budget of every agent (DESIGN §18).
	Budget func() store.Budget
	// TeamAutoStart reports whether solo agents may activate saved blueprints
	// without asking the user first (ADR 0029). Nil/false = ask first.
	TeamAutoStart func() bool
	// AutoTrustProjects reports whether Tofu should auto-confirm "Do you trust
	// this folder?" startup dialogs for registered projects and their worktrees
	// (ADR 0036). Nil/false = ask user in UI.
	AutoTrustProjects func() bool
	// Fallback returns the user's configured agent replacement chains (ADR 0035).
	Fallback func() settings.Fallback
	// DataDir holds daemon-managed files such as acp-transcripts/<agentID>.jsonl (ADR 0037).
	DataDir string
	// TofuExe is the path to the tofu binary, injected as per-session `tofu mcp` in ACP.
	TofuExe string
	// Runtime returns the user's per-agent runtime choice ("acp" vs "pty") (ADR 0037).
	Runtime func() settings.RuntimeSettings
	// StartACP overrides ACP process spawning in tests.
	StartACP func(ctx context.Context, kind string) (acp.Driver, error)
	// FetchAgyUsage overrides `agy usage --json` in tests.
	FetchAgyUsage func(ctx context.Context) ([]byte, error)
}

type Registry struct {
	d  Deps
	mu sync.Mutex // serialises everything that changes sessions or agents

	tracks map[string]*track // by agent id; guarded by mu
	hub    hub
	// What agents use of the subscriptions; guarded by mu.
	usage   *usage.Tracker
	scanned map[string]time.Time   // when each agent's transcripts were last read
	outside     map[string]*usage.File // transcripts of agents Tofu didn't start, by path
	tasks       map[string]string      // tasks to type into agents once they are ready
	dispatching map[string]bool        // agent id → async giveTask currently submitting input
	clearing    map[string]string      // agent id → old conversation id while waiting for /clear to settle
	ended    map[string]time.Time   // sessions that ended by themselves, to forget if empty (forget.go)

	typing sync.Map // agent id → *sync.Mutex: one message or answer at a time
	// windows holds each agent's context window size as its statusline
	// reported it (agent id → int64); read without mu by fill.
	windows    sync.Map
	running    sync.Map // agent id → store.Running, from the statusline
	agentModes sync.Map // agent id → permission mode string launched with
	waitingCmd sync.Map // agent id → string, running command label when not spending tokens
	turnBase   sync.Map // agent id → agent.Tokens, usage at the start of the current turn
	// handoffs are the teams' tasks in flight (team.go); persisted in SQLite.
	handoffs       []*Handoff
	handoffsLoaded bool
	hmu            sync.Mutex
	hnotify        chan struct{} // closed & replaced inside hset to wake WaitMany immediately
	// waits are the handoffs each agent waits for in `tofu team wait`
	// (agent id → handoff ids, one per call); guarded by hmu.
	waits map[string][]string
	// sessionSnaps keeps a baseline disk snapshot for non-git orchestra
	// sessions so `tofu team diff` works without git; guarded by hmu.
	sessionSnaps map[string]files.Snapshot
	// teamReqs holds pending temporary-team activation requests (ADR 0029),
	// keyed by session id; guarded by teamReqMu (read from Get/List without mu).
	teamReqMu sync.RWMutex
	teamReqs  map[string]*teamReqEntry
	// failoverNotified tracks "<sessionID>:<kind>" already broadcast for
	// Factory provider failover during the current 5h window (ADR 0031); guarded by mu.
	failoverNotified map[string]bool
	// relayLineage tracks consecutive automatic fallback hops per agent lineage,
	// and relayedFrom ensures an outgoing agent is never relayed twice (ADR 0035).
	relayLineage map[string]*relayChain
	relayedFrom  map[string]bool
	// autoTrusted tracks agent IDs whose startup folder-trust prompt was already
	// confirmed once, preventing any repeat loop (ADR 0036); guarded by mu.
	autoTrusted map[string]bool
	// lastUserAt tracks the latest unix timestamp of direct user input per
	// session, used to scope multi-model review loop caps (ADR 0039); guarded by mu.
	lastUserAt map[string]int64
	// Goals and steps of the conversations being read.
	progress transcript.Progress

	// Hybrid ACP runtime state (ADR 0037).
	acpDriverMu    sync.Mutex
	acpDrivers     map[string]acp.Driver  // kind -> shared multiplexed driver
	acpSessions    map[string]*acpSession // agentID -> live ACP session; guarded by mu
	preFactoryMode map[string]string      // agentID -> mode before Factory switch; guarded by mu
	agyUsageMu     sync.Mutex
	lastAgyUsage   time.Time

	umu       sync.Mutex
	untracked []Untracked
}

// Untracked is a pane on Tofu's multiplexer server that no agent owns.
type Untracked struct {
	MuxSession string `json:"mux_session"`
	Window     string `json:"window"`
	Pane       string `json:"pane"`
	Command    string `json:"command"`
}

// View is a session with its agents, as the API returns it.
type View struct {
	store.Session
	State  string        `json:"state"`
	Agents []store.Agent `json:"agents"`
	// Handoffs and shared board notes of a team (DESIGN §9.7, ADR 0028).
	Handoffs []Handoff        `json:"handoffs,omitempty"`
	Notes    []store.TeamNote `json:"notes,omitempty"`
	// TeamRequest is a pending request by an agent to activate a temporary
	// blueprint orchestra on this session (ADR 0029).
	TeamRequest *TeamRequest `json:"team_request,omitempty"`
}

func New(d Deps) *Registry {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Registry{
		d: d, tracks: map[string]*track{}, scanned: map[string]time.Time{},
		outside: map[string]*usage.File{}, tasks: map[string]string{}, dispatching: map[string]bool{}, clearing: map[string]string{},
		ended: map[string]time.Time{}, waits: map[string][]string{}, sessionSnaps: map[string]files.Snapshot{},
		teamReqs: map[string]*teamReqEntry{}, failoverNotified: map[string]bool{},
		relayLineage: map[string]*relayChain{}, relayedFrom: map[string]bool{}, autoTrusted: map[string]bool{},
		lastUserAt: map[string]int64{},
		acpDrivers: map[string]acp.Driver{}, acpSessions: map[string]*acpSession{}, preFactoryMode: map[string]string{},
		hnotify: make(chan struct{}),
	}
}

// MuxName is the multiplexer session name for an agent (ADR 0002).
func MuxName(project, agentID string) string { return "tofu-" + project + "-" + Short(agentID) }

// WindowName is the window name inside it (DESIGN §8.4).
func WindowName(kind, agentID string) string { return kind + "-" + Short(agentID) }

// --- sessions ---

type CreateOpts struct {
	Project  string               `json:"project"`
	Title    string               `json:"title,omitempty"`
	Agent    string               `json:"agent,omitempty"` // optional first agent
	Model    string               `json:"model,omitempty"`
	Effort   string               `json:"effort,omitempty"`
	Mode     string               `json:"mode,omitempty"`
	Worktree string               `json:"worktree,omitempty"` // optional git worktree for solo first agent
	Task     string               `json:"task,omitempty"`     // typed in once the first agent is ready
	Factory  *store.FactoryConfig `json:"factory,omitempty"`  // overnight/autonomous Factory mode config (ADR 0031)
	// Team makes it an orchestra (DESIGN §9.7): the first agent is the
	// orchestrator, started as its member says (Agent, Model… are ignored).
	Team *store.Team `json:"team,omitempty"`
}

// Create starts a session, plus its first agent if o.Agent is set. If the
// agent fails to start, the session is not kept and the error is returned.
func (r *Registry) Create(ctx context.Context, o CreateOpts) (View, error) {
	proj, err := r.d.Store.GetProject(ctx, o.Project)
	if errors.Is(err, store.ErrNotFound) {
		return View{}, fmt.Errorf("%w: unknown project %q", errs.BadRequest, o.Project)
	} else if err != nil {
		return View{}, err
	}
	first := AddOpts{Kind: o.Agent, Model: o.Model, Effort: o.Effort, Mode: o.Mode, Worktree: o.Worktree, Task: o.Task}
	if o.Team != nil {
		if err := r.checkTeam(o.Team); err != nil {
			return View{}, err
		}
		m, _ := o.Team.Member(store.Orchestrator)
		first = AddOpts{
			Kind: m.Kind, Model: m.Model, Effort: m.Effort, Mode: m.Mode,
			Task: o.Task, Role: m.Role, WarnPct: m.WarnPct, StopPct: m.StopPct,
			WeekWarnPct: m.WeekWarnPct, WeekStopPct: m.WeekStopPct,
		}
	}
	if first.Kind != "" {
		if err := r.checkKind(first.Kind); err != nil {
			return View{}, err
		}
		if err := first.check(); err != nil {
			return View{}, err
		}
	} else if o.Task != "" {
		return View{}, fmt.Errorf("%w: a task needs an agent", errs.BadRequest)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if proj.Archived { // working in it again brings it back
		if err := r.d.Store.SetProjectArchived(ctx, proj.ID, false); err != nil {
			return View{}, err
		}
	}
	now := r.d.Now()
	var fc *store.FactoryConfig
	if o.Factory != nil && o.Factory.Enabled {
		c := normalizeFactory(*o.Factory)
		fc = &c
		// Apply Sleep Safe quota caps if stricter/unset (ADR 0031).
		first.StopPct = applyFactoryCap(c, first.Kind, first.StopPct)
		if o.Team != nil {
			for i := range o.Team.Members {
				o.Team.Members[i].StopPct = applyFactoryCap(c, o.Team.Members[i].Kind, o.Team.Members[i].StopPct)
			}
		}
	}
	x := store.Session{ID: NewULID(now), ProjectID: proj.ID, Title: o.Title, CreatedAt: now.Unix(), UpdatedAt: now.Unix(), Team: o.Team, Factory: fc}
	if err := r.d.Store.InsertSession(ctx, x); err != nil {
		return View{}, err
	}
	if first.Kind != "" {
		if _, err := r.addAgentLocked(ctx, x, proj, first); err != nil {
			// Nothing ran in it, so nothing of it is kept.
			if _, e := r.forgetLocked(ctx, x.ID); e != nil {
				slog.Warn("forget session", "session", x.ID, "err", e)
			}
			return View{}, err
		}
	}
	r.publish(ctx, EventCreated, x.ID)
	return r.view(ctx, x.ID)
}

func (r *Registry) commands() map[string]string {
	if r.d.DynamicCommands != nil {
		if m := r.d.DynamicCommands(); m != nil {
			return m
		}
	}
	return r.d.Commands
}

func (r *Registry) commandFor(kind string) (string, bool) {
	cmd, ok := r.commands()[kind]
	return cmd, ok
}

// InstalledCodingAgents returns the sorted list of coding agent CLIs currently
// available to start on this device (excluding "shell").
func (r *Registry) InstalledCodingAgents() []string {
	cmds := r.commands()
	order := []string{"claude", "agy", "opencode", "codex"}
	out := make([]string, 0, len(order))
	for _, k := range order {
		if _, ok := cmds[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

func (r *Registry) checkKind(kind string) error {
	if _, ok := r.commandFor(kind); !ok {
		return fmt.Errorf("%w: unknown or uninstalled agent %q", errs.BadRequest, kind)
	}
	return nil
}

// resolveSession accepts a full ULID or the 6-char short id (live first).
func (r *Registry) resolveSession(ctx context.Context, ref string) (store.Session, error) {
	if len(ref) == 6 {
		all, err := r.d.Store.ListSessions(ctx, "", true)
		if err != nil {
			return store.Session{}, err
		}
		var match *store.Session
		for i, x := range all {
			if Short(x.ID) == strings.ToLower(ref) && (match == nil || (match.EndedAt != 0 && x.EndedAt == 0)) {
				match = &all[i]
			}
		}
		if match == nil {
			return store.Session{}, fmt.Errorf("%w: session %s", errs.NotFound, ref)
		}
		return *match, nil
	}
	x, err := r.d.Store.GetSession(ctx, strings.ToUpper(ref))
	if errors.Is(err, store.ErrNotFound) {
		return x, fmt.Errorf("%w: session %s", errs.NotFound, ref)
	}
	return x, err
}

func (r *Registry) view(ctx context.Context, id string) (View, error) {
	x, err := r.d.Store.GetSession(ctx, id)
	if err != nil {
		return View{}, err
	}
	return r.viewOf(ctx, x)
}

func (r *Registry) viewOf(ctx context.Context, x store.Session) (View, error) {
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return View{}, err
	}
	if agents == nil {
		agents = []store.Agent{}
	}
	for i := range agents {
		if agents[i], err = r.fill(ctx, agents[i]); err != nil {
			return View{}, err
		}
	}
	v := View{Session: x, Agents: agents, State: summaryState(x, agents)}
	if x.Team != nil {
		r.loadHandoffs(ctx)
		v.Handoffs = r.handoffsOf(x.ID)
		if ns, nerr := r.d.Store.ListTeamNotes(ctx, x.ID, maxTeamNotes); nerr == nil && len(ns) > 0 {
			v.Notes = ns
		}
		for _, h := range v.Handoffs { // the orchestrator waits for the user
			if h.State == HandApproval {
				for i := range v.Agents {
					if v.Agents[i].ID == h.From {
						v.Agents[i].Approvals++
					}
				}
			}
		}
		for i := range v.Agents {
			v.Agents[i].Waiting = r.waitingFor(v.Agents[i].ID, v.Handoffs)
		}
	}
	if req := r.pendingTeamRequest(x.ID); req != nil {
		v.TeamRequest = req
		for i := range v.Agents {
			if v.Agents[i].ID == req.Agent {
				v.Agents[i].Approvals++
			}
		}
	}
	return v, nil
}

func summaryState(x store.Session, agents []store.Agent) string {
	if x.EndedAt != 0 {
		return StateEnded
	}
	seen := map[string]bool{}
	for _, a := range agents {
		if a.EndedAt == 0 {
			seen[a.State] = true
		}
	}
	for _, s := range urgency {
		if seen[s] {
			return s
		}
	}
	if len(seen) > 0 {
		return StateStarting // unknown state names from later phases
	}
	return StateEmpty
}

func (r *Registry) Get(ctx context.Context, ref string) (View, error) {
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return View{}, err
	}
	return r.viewOf(ctx, x)
}

func (r *Registry) List(ctx context.Context, project string, includeEnded bool) ([]View, error) {
	xs, err := r.d.Store.ListSessions(ctx, project, includeEnded)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(xs))
	for _, x := range xs {
		v, err := r.viewOf(ctx, x)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *Registry) SetTitle(ctx context.Context, ref, title string) (View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return View{}, err
	}
	x.Title, x.UpdatedAt = title, r.d.Now().Unix()
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return View{}, err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return r.viewOf(ctx, x)
}

func normalizeFactory(c store.FactoryConfig) store.FactoryConfig {
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 3
	}
	if c.ClaudeCapPct < 0 {
		c.ClaudeCapPct = 0
	} else if c.ClaudeCapPct > 100 {
		c.ClaudeCapPct = 100
	}
	if c.AgyCapPct < 0 {
		c.AgyCapPct = 0
	} else if c.AgyCapPct > 100 {
		c.AgyCapPct = 100
	}
	c.VerifyCmd = strings.TrimSpace(c.VerifyCmd)
	return c
}

func applyFactoryCap(c store.FactoryConfig, kind string, cur *float64) *float64 {
	capPct := 0.0
	if kind == "claude" {
		capPct = c.ClaudeCapPct
	} else if kind == "agy" {
		capPct = c.AgyCapPct
	}
	if capPct <= 0 {
		return cur
	}
	if cur == nil || *cur == 0 || capPct < *cur {
		v := capPct
		return &v
	}
	return cur
}

// SetFactory toggles a live session between Co-Pilot and Factory mode in place,
// preserving all running agents, worktrees, and conversation history.
func (r *Registry) SetFactory(ctx context.Context, ref string, fc *store.FactoryConfig) (View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return View{}, err
	}
	if x.EndedAt != 0 {
		return View{}, fmt.Errorf("%w: cannot change mode of an ended session", errs.BadRequest)
	}
	now := r.d.Now()
	prevFactory := x.Factory
	wasFactory := prevFactory != nil && prevFactory.Enabled
	// Reset failover dedupe for this session on mode transition.
	prefix := x.ID + ":"
	for k := range r.failoverNotified {
		if strings.HasPrefix(k, prefix) {
			delete(r.failoverNotified, k)
		}
	}

	if fc != nil && fc.Enabled {
		c := normalizeFactory(*fc)
		x.Factory = &c
		// Tighten Sleep Safe caps on team blueprints and all live non-shell agents.
		if x.Team != nil {
			for i := range x.Team.Members {
				x.Team.Members[i].StopPct = applyFactoryCap(c, x.Team.Members[i].Kind, x.Team.Members[i].StopPct)
			}
		}
		var checkIDs []string
		if agents, err := r.d.Store.ListAgents(ctx, x.ID); err == nil {
			for _, a := range agents {
				if a.EndedAt != 0 || a.Kind == "shell" {
					continue
				}
				// Live ACP agents switch to Turbo (bypass) immediately in Factory mode (ADR 0037).
				modeChanged := false
				if a.Runtime == settings.RuntimeACP {
					prev := r.modeOf(ctx, a)
					if prev != "bypass" {
						r.preFactoryMode[a.ID] = prev
						bypass := "bypass"
						if err := r.setACPConfigLocked(ctx, &a, nil, nil, &bypass); err == nil {
							modeChanged = true
						}
					}
				}
				next := applyFactoryCap(c, a.Kind, a.StopPct)
				capChanged := next != a.StopPct && (a.StopPct == nil || next == nil || *a.StopPct != *next)
				if capChanged || modeChanged {
					if capChanged {
						a.StopPct = next
					}
					a.UpdatedAt = now.Unix()
					if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
						slog.Warn("apply factory config to live agent", "agent", a.ID, "err", err)
					} else if capChanged {
						checkIDs = append(checkIDs, a.ID)
					}
				}
			}
		}
		if !wasFactory {
			var parts []string
			if c.VerifyCmd != "" {
				parts = append(parts, "gate="+c.VerifyCmd)
			}
			if c.ClaudeCapPct > 0 {
				parts = append(parts, fmt.Sprintf("claude<=%.0f%%", c.ClaudeCapPct))
			}
			if c.AgyCapPct > 0 {
				parts = append(parts, fmt.Sprintf("agy<=%.0f%%", c.AgyCapPct))
			}
			if c.QuietNight {
				parts = append(parts, "quiet night")
			}
			suffix := ""
			if len(parts) > 0 {
				suffix = " (" + strings.Join(parts, ", ") + ")"
			}
			_ = r.d.Store.AddTeamMessage(ctx, store.TeamMessage{
				ID:      "msg-" + Short(NewULID(now)),
				Session: x.ID,
				From:    "tofu",
				To:      "all",
				Body:    "Mode switched: Co-Pilot → Factory" + suffix,
				At:      now.Unix(),
			})
		}
		x.UpdatedAt = now.Unix()
		if err := r.d.Store.UpdateSession(ctx, x); err != nil {
			return View{}, err
		}
		// Immediately enforce newly tightened Sleep Safe caps against already-accrued 5h usage.
		for _, id := range checkIDs {
			if err := r.checkBudget(ctx, id); err != nil {
				slog.Warn("enforce factory cap", "agent", id, "err", err)
			}
		}
		r.publish(ctx, EventUpdated, x.ID)
		return r.viewOf(ctx, x)
	} else {
		x.Factory = nil
		if wasFactory {
			factoryCapFor := func(kind string) float64 {
				switch kind {
				case "claude":
					return prevFactory.ClaudeCapPct
				case "agy":
					return prevFactory.AgyCapPct
				default:
					return 0
				}
			}
			if x.Team != nil {
				for i := range x.Team.Members {
					capPct := factoryCapFor(x.Team.Members[i].Kind)
					if capPct > 0 && x.Team.Members[i].StopPct != nil && *x.Team.Members[i].StopPct == capPct {
						x.Team.Members[i].StopPct = nil
					}
				}
			}
			if agents, err := r.d.Store.ListAgents(ctx, x.ID); err == nil {
				for _, a := range agents {
					if a.EndedAt != 0 || a.Kind == "shell" {
						continue
					}
					// Restore pre-Factory interactive mode for live ACP agents (ADR 0037).
					modeRestored := false
					if a.Runtime == settings.RuntimeACP {
						if prev, ok := r.preFactoryMode[a.ID]; ok {
							delete(r.preFactoryMode, a.ID)
							restore := prev
							if restore == "" {
								restore = "default"
							}
							if err := r.setACPConfigLocked(ctx, &a, nil, nil, &restore); err == nil {
								modeRestored = true
							}
						}
					}
					capPct := factoryCapFor(a.Kind)
					if (capPct > 0 && a.StopPct != nil && *a.StopPct == capPct) || modeRestored {
						old := a
						if capPct > 0 && a.StopPct != nil && *a.StopPct == capPct {
							a.StopPct = nil
						}
						a.UpdatedAt = now.Unix()
						if a.Stopped {
							rows, _ := r.d.Store.AgentUsage(ctx, a.ID)
							var total5h, totalWeek float64
							for _, u := range rows {
								total5h += u.Share5h
								totalWeek += u.ShareWeek
							}
							b := r.budgetOf(a)
							if (b.StopPct == 0 || total5h < b.StopPct) && (b.WeekStopPct == 0 || totalWeek < b.WeekStopPct) {
								a.Stopped = false
							}
						}
						if t, terr := r.trackOf(ctx, a); terr == nil {
							_ = r.saveObserved(ctx, old, a, t, false, true)
						} else {
							_ = r.d.Store.UpdateAgent(ctx, a)
						}
					}
				}
			}
			_ = r.d.Store.AddTeamMessage(ctx, store.TeamMessage{
				ID:      "msg-" + Short(NewULID(now)),
				Session: x.ID,
				From:    "tofu",
				To:      "all",
				Body:    "Mode switched: Factory → Co-Pilot (interactive control restored).",
				At:      now.Unix(),
			})
		}
	}

	x.UpdatedAt = now.Unix()
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return View{}, err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return r.viewOf(ctx, x)
}

// End kills all of a session's agents; the session becomes history, unless
// nothing happened in it (forget.go). The view returned is the ended session
// either way.
func (r *Registry) End(ctx context.Context, ref string) (View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return View{}, err
	}
	r.cancelTeamReqLocked(x.ID)
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return View{}, err
	}
	for _, a := range agents {
		if a.EndedAt == 0 {
			if err := r.killAgentLocked(ctx, a); err != nil {
				return View{}, err
			}
		}
	}
	if x, err = r.d.Store.GetSession(ctx, x.ID); err != nil {
		return View{}, err
	}
	if x.EndedAt == 0 { // also ends a session that never had agents
		now := r.d.Now().Unix()
		x.EndedAt, x.UpdatedAt = now, now
		if err := r.d.Store.UpdateSession(ctx, x); err != nil {
			return View{}, err
		}
	}
	v, err := r.view(ctx, x.ID)
	if err != nil {
		return v, err
	}
	if gone, err := r.forgetLocked(ctx, x.ID); err != nil || gone {
		return v, err
	}
	r.publish(ctx, EventEnded, x.ID)
	return v, nil
}

// Delete removes an ended session from history.
func (r *Registry) Delete(ctx context.Context, ref string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return err
	}
	if x.EndedAt == 0 {
		return fmt.Errorf("%w: session is live; end it first", errs.Conflict)
	}
	if err := r.d.Store.DeleteSession(ctx, x.ID); err != nil {
		return err
	}
	r.hub.send(Event{Type: EventDeleted, ID: x.ID})
	return nil
}

// Prune deletes sessions that ended more than retentionDays ago (0 = keep).
func (r *Registry) Prune(ctx context.Context, retentionDays int) (int, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cutoff := r.d.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour).Unix()
	n, err := r.d.Store.PruneSessions(ctx, cutoff)
	if err != nil || n == 0 {
		return n, err
	}
	e, err := r.snapshot(ctx)
	if err == nil {
		r.hub.send(e)
	}
	return n, err
}

// PruneAttachments removes orphaned files older than retentionDays inside each
// registered project's .tofu/attachments/ (0 = keep).
func (r *Registry) PruneAttachments(ctx context.Context, retentionDays int) int {
	if retentionDays <= 0 {
		return 0
	}
	projects, err := r.d.Store.ListProjects(ctx)
	if err != nil {
		return 0
	}
	maxAge := time.Duration(retentionDays) * 24 * time.Hour
	now := r.d.Now()
	total := 0
	for _, p := range projects {
		total += files.PruneAttachments(p.Root, maxAge, now)
	}
	return total
}

// syncSessionLocked ends a session whose agents have all ended, and reopens
// an ended session that has a live agent again. A session it ends is
// forgotten later if nothing happened in it (sweepLocked), unless the caller
// does it at once.
func (r *Registry) syncSessionLocked(ctx context.Context, sessionID string) error {
	x, err := r.d.Store.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	agents, err := r.d.Store.ListAgents(ctx, sessionID)
	if err != nil || len(agents) == 0 {
		return err
	}
	live := false
	for _, a := range agents {
		live = live || a.EndedAt == 0
	}
	now := r.d.Now().Unix()
	switch {
	case !live && x.EndedAt == 0:
		x.EndedAt, x.UpdatedAt = now, now
		r.ended[x.ID] = r.d.Now()
	case live && x.EndedAt != 0:
		x.EndedAt, x.UpdatedAt = 0, now
		delete(r.ended, x.ID)
	default:
		return nil
	}
	return r.d.Store.UpdateSession(ctx, x)
}
