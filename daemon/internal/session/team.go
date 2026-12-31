package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// A team (DESIGN §9.7, ADR 0024, ADR 0025, ADR 0028) works by handoffs: its
// orchestrator, or a lead the user put in the org chart, runs
// `tofu team ask <role> "<task>"` for a role that reports to it; Tofu types
// the task into an agent of that role (starting one if needed, with the
// role's brief first) and `tofu team wait` gives back its answer. Tofu only
// carries what the user and the leads wrote; it never writes to an agent on
// its own, and a handoff to a Claude agent waits for the user's approval
// unless the team allows otherwise.

// Handoff states.
const (
	HandApproval = "approval"    // waits for the user
	HandPaused   = "paused"      // held while the team is paused by the user
	HandRemote   = "remote"      // ready for the user's client to relay to another device
	HandStarting = "starting"    // its agent is starting; the task goes in once ready
	HandSent     = "sent"        // typed in, not started yet
	HandWorking  = "working"     // the agent is at it
	HandDone     = "done"        // the agent finished its turn
	HandNeeds    = "needs_input" // the agent needs the user (question, budget, or auth)
	HandEnded    = "ended"       // the agent was stopped or exited
	HandRefused  = "refused"     // the user said no
	HandCanceled = "canceled"    // its lead canceled it
)

// Reasons for HandNeeds and HandApproval.
const (
	ReasonQuestion  = "question"
	ReasonBudget    = "budget"
	ReasonAuth      = "auth"
	ReasonReviewCap = "review_cap"
)

// Handoff is one task the orchestrator gave another agent of its team.
type Handoff struct {
	ID            string   `json:"id"`
	Session       string   `json:"session"`
	From          string   `json:"from"`
	By            string   `json:"by"`           // the role of From
	To            string   `json:"to,omitempty"` // agent id, once there is one
	Role          string   `json:"role"`
	Kind          string   `json:"kind"`
	Device        string   `json:"device,omitempty"`
	RemoteSession string   `json:"remote_session,omitempty"`
	RemoteAgent   string   `json:"remote_agent,omitempty"`
	RemoteReply   string   `json:"remote_reply,omitempty"`
	Text          string   `json:"text"`
	State         string   `json:"state"`
	Reason        string   `json:"reason,omitempty"` // question | budget | auth (for HandNeeds)
	At            int64    `json:"at"`
	DoneAt        int64    `json:"done_at,omitempty"`
	Fresh         bool     `json:"fresh,omitempty"`
	Worktree      string   `json:"worktree,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Files         []string `json:"files,omitempty"`
	Tokens        int64    `json:"tokens,omitempty"`
	WTCommits     int      `json:"wt_commits,omitempty"`
	WTDirty       int      `json:"wt_dirty,omitempty"`
	WTStat        string   `json:"wt_stat,omitempty"`
	GateAlerts    []string `json:"gate_alerts,omitempty"`

	startTokens  int64
	startSnap    files.Snapshot
	filesScanned bool
}

// AskOpts configures a team handoff (ADR 0024, ADR 0025, ADR 0028).
type AskOpts struct {
	To       string
	Text     string
	Fresh    bool   // clear an idle agent's context (/clear) before sending the task
	Worktree string // optional git worktree name for a new agent (or to match an existing one)
}

// WaitResult is one handoff returned by WaitMany, with its reply when done.
type WaitResult struct {
	Handoff Handoff `json:"handoff"`
	Reply   string  `json:"reply,omitempty"`
}

// RelayUpdate reports state and reply updates for a remote handoff relayed by
// the user's client over Tailscale (ADR 0027).
type RelayUpdate struct {
	State         string `json:"state"`
	RemoteSession string `json:"remote_session,omitempty"`
	RemoteAgent   string `json:"remote_agent,omitempty"`
	Reply         string `json:"reply,omitempty"`
}

// open reports whether the handoff still holds its agent.
func (h *Handoff) open() bool {
	return h.State == HandApproval || h.State == HandPaused || h.State == HandRemote || h.State == HandStarting || h.State == HandSent || h.State == HandWorking || h.State == HandNeeds
}

// decided reports whether the user already gave this answer: let it through
// (ok) or refused it.
func (h *Handoff) decided(ok bool) bool {
	if !ok {
		return h.State == HandRefused
	}
	return h.State == HandDone || (h.open() && h.State != HandApproval)
}

// sameRequest finds a task the user hasn't let through yet that its agent
// hands out again, word by word: agents repeat a call that seemed to fail, and
// the user would be asked twice for one thing.
func (r *Registry) sameRequest(from store.Agent, opts AskOpts) *Handoff {
	i := slices.IndexFunc(r.handoffs, func(h *Handoff) bool {
		return h.State == HandApproval && h.From == from.ID && h.Text == opts.Text && h.Worktree == opts.Worktree &&
			(h.Role == opts.To || (h.To != "" && h.To == opts.To))
	})
	if i < 0 {
		return nil
	}
	return r.handoffs[i]
}

const (
	maxHandoffs    = 200 // kept in memory per daemon, oldest finished ones go first
	maxWait        = 9 * time.Minute
	// questionGrace: a wait goes on this long while the user answers a worker's
	// question, so a quick "Allow" doesn't end it (ADR 0049).
	questionGrace = time.Minute
	maxReply       = 30_000
	maxTouchedFile = 50
	maxTeamNotes   = 40
	maxTeamNoteLen = 500
)

// clearGrace bounds how long --fresh waits for /clear to switch conversations
// before delivering the queued task anyway.
var clearGrace = 3 * time.Second

func supportsClear(kind string) bool { return kind == "claude" || kind == "agy" }

// roleWorktreeName returns a valid git worktree name (≤ 40 chars) for a role's
// isolated worker agent.
func roleWorktreeName(role, handoffID string) string {
	suffix := strings.TrimPrefix(strings.ToLower(handoffID), "h-")
	if len(suffix) > 6 {
		suffix = suffix[len(suffix)-6:]
	}
	if suffix == "" {
		suffix = "wt"
	}
	maxRole := 40 - 1 - len(suffix)
	r := strings.ToLower(role)
	if len(r) > maxRole {
		r = strings.TrimRight(r[:maxRole], "-")
	}
	if r == "" {
		return "w-" + suffix
	}
	return r + "-" + suffix
}

func handoffToRecord(h Handoff) store.HandoffRecord {
	return store.HandoffRecord{
		ID: h.ID, Session: h.Session, From: h.From, By: h.By, To: h.To,
		Role: h.Role, Kind: h.Kind, Device: h.Device,
		RemoteSession: h.RemoteSession, RemoteAgent: h.RemoteAgent, RemoteReply: h.RemoteReply,
		Text: h.Text, State: h.State, Reason: h.Reason, At: h.At, DoneAt: h.DoneAt,
		Fresh: h.Fresh, Worktree: h.Worktree, Branch: h.Branch,
		Files: slices.Clone(h.Files), Tokens: h.Tokens,
		WTCommits: h.WTCommits, WTDirty: h.WTDirty, WTStat: h.WTStat,
		GateAlerts: slices.Clone(h.GateAlerts),
	}
}

func handoffFromRecord(rec store.HandoffRecord) Handoff {
	return Handoff{
		ID: rec.ID, Session: rec.Session, From: rec.From, By: rec.By, To: rec.To,
		Role: rec.Role, Kind: rec.Kind, Device: rec.Device,
		RemoteSession: rec.RemoteSession, RemoteAgent: rec.RemoteAgent, RemoteReply: rec.RemoteReply,
		Text: rec.Text, State: rec.State, Reason: rec.Reason, At: rec.At, DoneAt: rec.DoneAt,
		Fresh: rec.Fresh, Worktree: rec.Worktree, Branch: rec.Branch,
		Files: rec.Files, Tokens: rec.Tokens,
		WTCommits: rec.WTCommits, WTDirty: rec.WTDirty, WTStat: rec.WTStat,
		GateAlerts:   rec.GateAlerts,
		filesScanned: rec.State == HandDone && len(rec.Files) > 0,
	}
}

// loadHandoffs restores persisted handoffs from SQLite once per daemon run.
// Safe to call with or without r.mu held.
func (r *Registry) loadHandoffs(ctx context.Context) {
	r.hmu.Lock()
	loaded := r.handoffsLoaded
	r.hmu.Unlock()
	if loaded || r.d.Store == nil {
		return
	}
	recs, err := r.d.Store.ListHandoffs(ctx, "", maxHandoffs)
	if err != nil {
		slog.Debug("load handoffs", "err", err)
		return
	}
	r.hmu.Lock()
	defer r.hmu.Unlock()
	if r.handoffsLoaded {
		return
	}
	r.handoffsLoaded = true
	existing := map[string]bool{}
	for _, h := range r.handoffs {
		existing[h.ID] = true
	}
	var merged []*Handoff
	for _, rec := range recs {
		if !existing[rec.ID] {
			h := handoffFromRecord(rec)
			merged = append(merged, &h)
		}
	}
	r.handoffs = append(merged, r.handoffs...)
}

func (r *Registry) saveHandoff(ctx context.Context, h Handoff) {
	if r.d.Store == nil {
		return
	}
	if err := r.d.Store.PutHandoff(ctx, handoffToRecord(h)); err != nil {
		slog.Debug("save handoff", "id", h.ID, "err", err)
	}
}

// TeamView is what `tofu team list` shows an agent of a team.
type TeamView struct {
	Me       string           `json:"me"` // the caller's role
	Team     store.Team       `json:"team"`
	Agents   []store.Agent    `json:"agents"`
	Handoffs []Handoff        `json:"handoffs"`
	Notes    []store.TeamNote `json:"notes,omitempty"`
}

// teamCaller checks who runs `tofu team`: a live agent of a team, with the
// key it was started with.
func (r *Registry) teamCaller(ctx context.Context, agentID, key string) (store.Agent, store.Session, error) {
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if err != nil || !keyMatches(a, key) || a.EndedAt != 0 {
		return a, store.Session{}, fmt.Errorf("%w: only an agent of a team, started by Tofu, can do this", errs.Forbidden)
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return a, x, err
	}
	if x.Team == nil {
		return a, x, fmt.Errorf("%w: this session has no team", errs.Forbidden)
	}
	return a, x, nil
}

// Team shows the caller its team: roles, agents (with context, usage and
// worktree) and handoffs (with files touched, worktree status and tokens).
func (r *Registry) Team(ctx context.Context, agentID, key string) (TeamView, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	a, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		r.mu.Unlock()
		return TeamView{}, err
	}
	proj, _ := r.d.Store.GetProject(ctx, x.ProjectID)
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		r.mu.Unlock()
		return TeamView{}, err
	}
	handoffs := r.handoffsOf(x.ID)
	live := []store.Agent{}
	for _, o := range agents {
		if o.EndedAt == 0 {
			if filled, ferr := r.fill(ctx, o); ferr == nil {
				o = filled
			}
			o.Waiting = r.waitingFor(o.ID, handoffs)
			live = append(live, o)
		}
	}
	// The roles without their briefs and places: each agent got its own
	// brief already, and the list stays short.
	t := *x.Team
	t.Members = slices.Clone(t.Members)
	for i := range t.Members {
		m := &t.Members[i]
		m.Brief, m.Context, m.X, m.Y = "", "", 0, 0
	}
	var toScan []Handoff
	for _, h := range handoffs {
		if h.State == HandDone && h.Device == "" && ((!h.filesScanned && h.To != "") || h.Worktree != "") {
			toScan = append(toScan, h)
		}
	}
	r.mu.Unlock()

	if len(toScan) > 0 {
		type scanOut struct {
			files   []string
			scanned bool
			tokens  int64
			wt      *project.WorktreeInfo
		}
		resMap := map[string]scanOut{}
		for _, h := range toScan {
			var so scanOut
			if !h.filesScanned && h.To != "" {
				_, fs := r.turnOutcome(ctx, h, proj.Root)
				so.files, so.scanned = fs, true
				if h.Tokens == 0 {
					if d := r.agentTotalTokens(ctx, h.To) - h.startTokens; d > 0 {
						so.tokens = d
					}
				}
			}
			if h.Worktree != "" && proj.Root != "" {
				if info, err := project.WorktreeStatus(ctx, proj.Root, h.Worktree); err == nil {
					so.wt = &info
				}
			}
			resMap[h.ID] = so
		}
		var updated []Handoff
		r.mu.Lock()
		r.hset(func() {
			for _, h := range r.handoffs {
				so, ok := resMap[h.ID]
				if !ok {
					continue
				}
				changed := false
				if so.scanned {
					h.Files, h.filesScanned, changed = so.files, true, true
				}
				if so.tokens > 0 && h.Tokens == 0 {
					h.Tokens, changed = so.tokens, true
				}
				if so.wt != nil && (h.WTCommits != so.wt.Commits || h.WTDirty != so.wt.Dirty || h.WTStat != so.wt.Stat) {
					h.WTCommits, h.WTDirty, h.WTStat, changed = so.wt.Commits, so.wt.Dirty, so.wt.Stat, true
				}
				if changed {
					updated = append(updated, *h)
				}
			}
		})
		handoffs = r.handoffsOf(x.ID)
		r.mu.Unlock()
		for _, u := range updated {
			r.saveHandoff(ctx, u)
		}
	}
	notes, _ := r.d.Store.ListTeamNotes(ctx, x.ID, maxTeamNotes)
	return TeamView{Me: a.Role, Team: t, Agents: live, Handoffs: handoffs, Notes: notes}, nil
}

// Ask hands a task to an agent of the team: an agent id, or a role, which
// takes a free agent of that role or starts one.
func (r *Registry) Ask(ctx context.Context, agentID, key, to, text string) (Handoff, error) {
	return r.AskWithOpts(ctx, agentID, key, AskOpts{To: to, Text: text})
}

// AskWithOpts hands a task to an agent of the team with optional context
// clearing (--fresh) and git worktree isolation (--worktree).
func (r *Registry) AskWithOpts(ctx context.Context, agentID, key string, opts AskOpts) (Handoff, error) {
	r.loadHandoffs(ctx)
	opts.Text = strings.TrimSpace(opts.Text)
	opts.To = strings.TrimSpace(opts.To)
	opts.Worktree = strings.TrimSpace(opts.Worktree)
	if opts.Text == "" || len(opts.Text) > maxMessage {
		return Handoff{}, fmt.Errorf("%w: the task is empty or longer than %d characters", errs.BadRequest, maxMessage)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		return Handoff{}, err
	}
	if len(x.Team.Reports(from.Role)) == 0 {
		return Handoff{}, fmt.Errorf("%w: no role reports to you; answer your lead by finishing your turn", errs.Forbidden)
	}
	if opts.Worktree != "" {
		proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
		if err != nil {
			return Handoff{}, err
		}
		if _, err := project.WorktreePath(proj.Root, opts.Worktree); err != nil {
			return Handoff{}, err
		}
	}
	if h := r.sameRequest(from, opts); h != nil {
		return *h, nil
	}
	target, m, err := r.pickTarget(ctx, x, from, opts)
	if err != nil {
		return Handoff{}, err
	}
	now := r.d.Now()
	device := ""
	if !r.isLocalDevice(m.Device) {
		device = m.Device
	}
	fresh := opts.Fresh || (m.Fresh && supportsClear(m.Kind))
	h := &Handoff{
		ID: "h-" + strings.ToLower(NewULID(now)[16:]), Session: x.ID, From: from.ID, By: from.Role, To: target.ID,
		Role: m.Role, Kind: m.Kind, Device: device, Text: opts.Text, At: now.Unix(),
		Fresh: fresh, Worktree: opts.Worktree,
	}
	if x.Team.Paused {
		h.State = HandPaused
		r.keepHandoff(h)
		r.saveHandoff(ctx, *h)
		r.publish(ctx, EventUpdated, x.ID)
		return *h, nil
	}
	if cap := x.Team.EffectiveMaxReviewLoops(); cap > 0 && r.reviewLoopCapReachedLocked(x.ID, from.Role, m.Role, cap) {
		h.State = HandApproval
		h.Reason = ReasonReviewCap
		r.resurfaceSessionLocked(ctx, x.ID, false)
		r.keepHandoff(h)
		r.saveHandoff(ctx, *h)
		r.publish(ctx, EventUpdated, x.ID)
		return *h, nil
	}
	if h.Kind == "claude" && !x.Team.ClaudeAuto {
		h.State = HandApproval
		r.resurfaceSessionLocked(ctx, x.ID, false)
		r.keepHandoff(h)
		r.saveHandoff(ctx, *h)
		r.publish(ctx, EventUpdated, x.ID)
		return *h, nil
	}
	if err := r.deliverLocked(ctx, x, h, m); err != nil {
		return Handoff{}, err
	}
	if h.State == HandRemote {
		r.resurfaceSessionLocked(ctx, x.ID, false)
	}
	r.keepHandoff(h)
	r.saveHandoff(ctx, *h)
	r.publish(ctx, EventUpdated, x.ID)
	return *h, nil
}

func isReviewRole(role string) bool {
	r := strings.ToLower(strings.TrimSpace(role))
	for _, kw := range []string{"review", "verify", "verif", "audit", "qa", "critic", "check", "test"} {
		if strings.Contains(r, kw) {
			return true
		}
	}
	return false
}

// reviewLoopCapReachedLocked reports whether asking toRole from fromRole would
// exceed maxLoops consecutive automated review/bounce rounds since the last
// user message in sessionID (ADR 0039). Caller holds r.mu.
func (r *Registry) reviewLoopCapReachedLocked(sessionID, fromRole, toRole string, maxLoops int) bool {
	if maxLoops <= 0 {
		return false
	}
	since := r.lastUserAt[sessionID]
	r.hmu.Lock()
	var done []Handoff
	for _, h := range r.handoffs {
		if h.Session == sessionID && h.State == HandDone && h.At >= since {
			done = append(done, *h)
		}
	}
	r.hmu.Unlock()
	if len(done) < maxLoops {
		return false
	}
	// 1. Repeated handoffs to the same review/verify/audit role since last user message.
	if isReviewRole(toRole) {
		count := 0
		for _, h := range done {
			if h.Role == toRole {
				count++
			}
		}
		if count >= maxLoops {
			return true
		}
	}
	// 2. Direct A -> B -> A -> B ping-pong between two roles.
	direct := 0
	for _, h := range done {
		if (h.By == fromRole && h.Role == toRole) || (h.By == toRole && h.Role == fromRole) {
			direct++
		}
	}
	if direct >= maxLoops*2 {
		return true
	}
	// 3. Lead-mediated alternating bounce: lead -> X -> lead -> Y -> lead -> X -> lead -> Y...
	var fromDone []string
	for _, h := range done {
		if h.By == fromRole {
			fromDone = append(fromDone, h.Role)
		}
	}
	need := maxLoops * 2
	if len(fromDone) >= need {
		tail := fromDone[len(fromDone)-need:]
		other := tail[len(tail)-1]
		if other != toRole {
			// Check strict alternation: ..., toRole, other, toRole, other (next is toRole).
			alt := true
			for i := 0; i < need; i++ {
				want := toRole
				if i%2 == 1 {
					want = other
				}
				if tail[i] != want {
					alt = false
					break
				}
			}
			if alt {
				return true
			}
		}
	}
	return false
}

// pickTarget finds the agent a handoff goes to; a zero agent means one of
// the role must be started.
func (r *Registry) pickTarget(ctx context.Context, x store.Session, from store.Agent, opts AskOpts) (store.Agent, store.Member, error) {
	to := opts.To
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return store.Agent{}, store.Member{}, err
	}
	busy := func(id string) bool {
		return slices.ContainsFunc(r.handoffs, func(h *Handoff) bool { return h.To == id && h.open() })
	}
	for _, a := range agents { // an agent named by id
		if a.ID == to || (len(to) >= 6 && strings.HasSuffix(a.ID, strings.ToUpper(to))) {
			m, ok := x.Team.Member(a.Role)
			switch {
			case a.EndedAt != 0 || !ok:
				return a, m, fmt.Errorf("%w: %s is not a running agent of the team", errs.Conflict, to)
			case a.ID == from.ID:
				return a, m, fmt.Errorf("%w: an agent can't hand itself a task", errs.BadRequest)
			case m.Lead() != from.Role:
				return a, m, fmt.Errorf("%w: %s doesn't report to you (%s)", errs.Forbidden, a.Role, reportNames(x.Team, from.Role))
			case busy(a.ID):
				return a, m, fmt.Errorf("%w: %s is still on another task; wait for it", errs.Conflict, to)
			case opts.Worktree != "" && a.Worktree != opts.Worktree:
				return a, m, fmt.Errorf("%w: %s is in worktree %q, not %q", errs.Conflict, to, a.Worktree, opts.Worktree)
			case opts.Fresh && !supportsClear(a.Kind):
				return a, m, fmt.Errorf("%w: %s does not support --fresh (only claude and agy)", errs.BadRequest, a.Kind)
			}
			return a, m, nil
		}
	}
	m, ok := x.Team.Member(strings.ToLower(to))
	if !ok || m.Role == store.Orchestrator {
		return store.Agent{}, m, fmt.Errorf("%w: no role %q in this team (yours: %s)", errs.BadRequest, to, reportNames(x.Team, from.Role))
	}
	if m.Lead() != from.Role {
		return store.Agent{}, m, fmt.Errorf("%w: %s reports to %s, not to you (yours: %s)", errs.Forbidden, m.Role, m.Lead(), reportNames(x.Team, from.Role))
	}
	if !r.isLocalDevice(m.Device) {
		n := 0
		for _, h := range r.handoffs {
			if h.Session == x.ID && h.Role == m.Role && h.open() {
				n++
			}
		}
		if n >= max(m.Max, 1) {
			return store.Agent{}, m, fmt.Errorf("%w: every %s is busy (%d at most); wait for one", errs.Conflict, m.Role, max(m.Max, 1))
		}
		return store.Agent{}, m, nil
	}
	n := 0
	var elsewhere *store.Agent // free, but in another worktree
	for _, a := range agents {
		if a.Role != m.Role || a.EndedAt != 0 {
			continue
		}
		n++
		if opts.Worktree != "" && a.Worktree != opts.Worktree {
			if !busy(a.ID) && a.State == StateIdle {
				elsewhere = &a
			}
			continue
		}
		if opts.Fresh && !supportsClear(a.Kind) {
			continue
		}
		if !busy(a.ID) && (a.State == StateIdle || a.State == StateStarting) {
			return a, m, nil
		}
	}
	// Approvals not yet given hold a place too.
	n += len(slices.DeleteFunc(slices.Clone(r.handoffs), func(h *Handoff) bool {
		return h.Session != x.ID || h.Role != m.Role || h.To != "" || !h.open()
	}))
	if n >= max(m.Max, 1) {
		if elsewhere != nil {
			return store.Agent{}, m, fmt.Errorf("%w: the %s is free, but works in worktree %q, not %q; ask without a worktree to use it there, or stop it (%s) to start one in %q",
				errs.Conflict, m.Role, elsewhere.Worktree, opts.Worktree, Short(elsewhere.ID), opts.Worktree)
		}
		return store.Agent{}, m, fmt.Errorf("%w: every %s is busy (%d at most); wait for one", errs.Conflict, m.Role, max(m.Max, 1))
	}
	return store.Agent{}, m, nil
}

// deliverLocked types a handoff's task into its agent, or starts the agent
// with it as its task, after the role's brief: the user's words for that
// role, built and shown by the client (ADR 0025).
func (r *Registry) deliverLocked(ctx context.Context, x store.Session, h *Handoff, m store.Member) error {
	if !r.isLocalDevice(m.Device) {
		r.hset(func() {
			h.Device = m.Device
			h.State = HandRemote
		})
		return nil
	}
	if h.To == "" {
		proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
		if err != nil {
			return err
		}
		if len(FirstMessage(m, h.Text)) > maxMessage {
			return fmt.Errorf("%w: the task and %s's brief together are longer than %d characters", errs.BadRequest, m.Role, maxMessage)
		}
		wt := h.Worktree
		if wt == "" && m.Worktree {
			wt = roleWorktreeName(m.Role, h.ID)
		}
		var startSnap files.Snapshot
		if wt == "" && proj.Root != "" {
			startSnap = files.TakeSnapshot(proj.Root)
			r.ensureSessionSnap(x.ID, startSnap)
		}
		a, err := r.addAgentLocked(ctx, x, proj, AddOpts{
			Kind: m.Kind, Model: m.Model, Effort: m.Effort, Mode: m.Mode, Role: m.Role,
			Brief: m.Brief, Task: h.Text, Worktree: wt, WarnPct: m.WarnPct, StopPct: m.StopPct,
		WeekWarnPct: m.WeekWarnPct, WeekStopPct: m.WeekStopPct,
		})
		if err != nil {
			return err
		}
		r.hset(func() { h.To, h.State, h.Worktree, h.Branch, h.startSnap = a.ID, HandStarting, a.Worktree, a.Branch, startSnap })
		return nil
	}
	a, err := r.d.Store.GetAgent(ctx, h.To)
	if err != nil {
		return err
	}
	if a.EndedAt != 0 {
		return fmt.Errorf("%w: that agent has ended", errs.Conflict)
	}
	startToks := r.agentTotalTokens(ctx, a.ID)
	var startSnap files.Snapshot
	if a.Worktree == "" && a.Cwd != "" {
		startSnap = files.TakeSnapshot(a.Cwd)
		r.ensureSessionSnap(x.ID, startSnap)
	}
	if h.Fresh {
		if a.Runtime == settings.RuntimeACP {
			if freshA, ferr := r.freshACPLocked(ctx, a); ferr != nil {
				return ferr
			} else {
				a = freshA
			}
			msg := h.Text
			if s := r.acpSessions[a.ID]; s == nil || s.systemAppend == "" {
				msg = FirstMessage(m, h.Text)
			}
			if len(msg) > maxMessage {
				return fmt.Errorf("%w: the task and %s's brief together are longer than %d characters", errs.BadRequest, m.Role, maxMessage)
			}
			r.tasks[a.ID] = msg
			r.hset(func() {
				h.State, h.Worktree, h.Branch, h.startTokens, h.startSnap = HandSent, a.Worktree, a.Branch, startToks, startSnap
			})
			r.giveTask(a)
			return nil
		}
		if !supportsClear(a.Kind) {
			return fmt.Errorf("%w: %s does not support --fresh (only claude and agy)", errs.BadRequest, a.Kind)
		}
		// Native --agent survives /clear with zero brief re-injection (ADR 0036).
		msg := h.Text
		if !(m.NativeAgent && (a.Kind == "claude" || a.Kind == "agy")) {
			msg = FirstMessage(m, h.Text)
		}
		if len(msg) > maxMessage {
			return fmt.Errorf("%w: the task and %s's brief together are longer than %d characters", errs.BadRequest, m.Role, maxMessage)
		}
		r.clearing[a.ID] = a.Conversation
		r.tasks[a.ID] = msg
		r.hset(func() {
			h.State, h.Worktree, h.Branch, h.startTokens, h.startSnap = HandStarting, a.Worktree, a.Branch, startToks, startSnap
		})
		r.sendClearAndQueue(a)
		return nil
	}
	r.tasks[a.ID] = h.Text
	r.hset(func() {
		h.State, h.Worktree, h.Branch, h.startTokens, h.startSnap = HandSent, a.Worktree, a.Branch, startToks, startSnap
	})
	r.giveTask(a) // now if it is idle, else once it is
	return nil
}

// sendClearAndQueue types /clear into an idle agent and ensures the queued
// task is delivered once the conversation switches (or after clearGrace).
func (r *Registry) sendClearAndQueue(a store.Agent) {
	go func() {
		bg := context.Background()
		if err := r.inputInternal(bg, a.SessionID, a.ID, "/clear", true, false); err != nil {
			r.mu.Lock()
			delete(r.clearing, a.ID)
			if cur, err2 := r.d.Store.GetAgent(bg, a.ID); err2 == nil {
				r.giveTask(cur)
			}
			r.mu.Unlock()
			return
		}
		time.Sleep(clearGrace)
		r.mu.Lock()
		if _, still := r.clearing[a.ID]; still {
			delete(r.clearing, a.ID)
			if cur, err := r.d.Store.GetAgent(bg, a.ID); err == nil {
				r.giveTask(cur)
			}
		}
		r.mu.Unlock()
	}()
}

// Approve lets a handoff waiting for the user go on (with text edited, if
// given) or refuses it.
func (r *Registry) Approve(ctx context.Context, sessionRef, id string, ok bool, text string) (Handoff, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return Handoff{}, err
	}
	i := slices.IndexFunc(r.handoffs, func(h *Handoff) bool { return h.ID == id && h.Session == x.ID })
	if i < 0 {
		return Handoff{}, fmt.Errorf("%w: no such handoff", errs.NotFound)
	}
	h := r.handoffs[i]
	if h.State != HandApproval {
		if h.decided(ok) && (text == "" || strings.TrimSpace(text) == h.Text) {
			return *h, nil // answered already, on another screen: nothing to complain about
		}
		return *h, fmt.Errorf("%w: it is no longer waiting for you", errs.Conflict)
	}
	defer r.publish(ctx, EventUpdated, x.ID)
	if !ok {
		r.hset(func() { h.State, h.DoneAt = HandRefused, r.d.Now().Unix() })
		r.saveHandoff(ctx, *h)
		return *h, nil
	}
	if text = strings.TrimSpace(text); text != "" {
		if len(text) > maxMessage {
			return *h, fmt.Errorf("%w: the task is too long", errs.BadRequest)
		}
		r.hset(func() { h.Text = text })
	}
	if x.Team == nil {
		return *h, fmt.Errorf("%w: this session has no team", errs.Conflict)
	}
	if x.Team.Paused {
		r.hset(func() { h.State = HandPaused })
		r.saveHandoff(ctx, *h)
		return *h, nil
	}
	m, hasRole := x.Team.Member(h.Role)
	if !hasRole {
		return *h, fmt.Errorf("%w: role %q is no longer in this team", errs.Conflict, h.Role)
	}
	if h.To != "" { // the agent it was for may have ended or got busy since
		busyElsewhere := slices.ContainsFunc(r.handoffs, func(o *Handoff) bool {
			return o.ID != h.ID && o.To == h.To && o.open()
		})
		a, err := r.d.Store.GetAgent(ctx, h.To)
		if err != nil || a.EndedAt != 0 || busyElsewhere || a.State == StateWorking || a.State == StateStarting || a.State == StateNeedsInput {
			r.hset(func() { h.To = "" })
		}
	}
	if err := r.deliverLocked(ctx, x, h, m); err != nil {
		return *h, err
	}
	if h.Reason == ReasonReviewCap {
		r.hset(func() { h.Reason = "" })
	}
	r.saveHandoff(ctx, *h)
	return *h, nil
}

// CancelHandoff cancels an open handoff (e.g. one waiting for approval or
// stuck) so it frees up the role's slot without killing the worker process.
func (r *Registry) CancelHandoff(ctx context.Context, agentID, key, id string) (Handoff, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		r.mu.Unlock()
		return Handoff{}, err
	}
	i := slices.IndexFunc(r.handoffs, func(h *Handoff) bool { return h.ID == id && h.Session == x.ID })
	if i < 0 {
		r.mu.Unlock()
		return Handoff{}, fmt.Errorf("%w: no handoff %s in this team", errs.NotFound, id)
	}
	h := r.handoffs[i]
	m, _ := x.Team.Member(h.Role)
	if from.Role != store.Orchestrator && h.By != from.Role && m.Lead() != from.Role {
		r.mu.Unlock()
		return Handoff{}, fmt.Errorf("%w: only its lead or the orchestrator can cancel %s", errs.Forbidden, id)
	}
	if !h.open() {
		cur := *h
		r.mu.Unlock()
		return cur, fmt.Errorf("%w: handoff %s is already %s", errs.Conflict, id, cur.State)
	}
	var interruptMux string
	if h.To != "" {
		delete(r.tasks, h.To)
		delete(r.dispatching, h.To)
		delete(r.clearing, h.To)
		if a, err := r.d.Store.GetAgent(ctx, h.To); err == nil && a.EndedAt == 0 && (a.State == StateWorking || a.State == StateNeedsInput) {
			if a.Runtime == settings.RuntimeACP {
				r.cancelACPLocked(a)
			} else {
				interruptMux = a.MuxSession
			}
		}
	}
	r.hset(func() {
		h.State, h.Reason, h.DoneAt = HandCanceled, "", r.d.Now().Unix()
	})
	snapshot := *h
	r.saveHandoff(ctx, snapshot)
	r.publish(ctx, EventUpdated, x.ID)
	r.mu.Unlock()
	if interruptMux != "" {
		_ = r.d.Mux.SendKeys(ctx, interruptMux, "Escape")
	}
	return snapshot, nil
}

// RelayHandoff updates a remote handoff's state, remote ids, and final reply
// as the user's client relays it to and from the target device (ADR 0027).
func (r *Registry) RelayHandoff(ctx context.Context, sessionRef, id string, u RelayUpdate) (Handoff, error) {
	r.loadHandoffs(ctx)
	switch u.State {
	case HandStarting, HandSent, HandWorking, HandNeeds, HandDone, HandEnded, HandRefused, HandCanceled:
	default:
		return Handoff{}, fmt.Errorf("%w: invalid relay state %q", errs.BadRequest, u.State)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return Handoff{}, err
	}
	i := slices.IndexFunc(r.handoffs, func(h *Handoff) bool { return h.ID == id && h.Session == x.ID })
	if i < 0 {
		return Handoff{}, fmt.Errorf("%w: no such handoff", errs.NotFound)
	}
	h := r.handoffs[i]
	if h.Device == "" {
		return *h, fmt.Errorf("%w: handoff %s is not a remote handoff", errs.Conflict, id)
	}
	if h.State == HandApproval {
		return *h, fmt.Errorf("%w: handoff %s is still waiting for approval", errs.Conflict, id)
	}
	if !h.open() {
		return *h, fmt.Errorf("%w: handoff %s is already closed", errs.Conflict, id)
	}
	r.hset(func() {
		if u.RemoteSession != "" {
			h.RemoteSession = u.RemoteSession
		}
		if u.RemoteAgent != "" {
			h.RemoteAgent = u.RemoteAgent
		}
		h.State = u.State
		if u.Reply != "" {
			h.RemoteReply = clip(u.Reply, maxReply)
		}
		if u.State == HandDone || u.State == HandEnded || u.State == HandRefused || u.State == HandCanceled {
			h.DoneAt = r.d.Now().Unix()
		}
	})
	r.saveHandoff(ctx, *h)
	r.publish(ctx, EventUpdated, x.ID)
	return *h, nil
}

// Wait blocks until a handoff's agent finishes its turn, asks the user, or
// ends, or until timeout; then it returns the handoff and, when finished,
// what the agent answered.
func (r *Registry) Wait(ctx context.Context, agentID, key, id string, timeout time.Duration) (Handoff, string, error) {
	res, err := r.WaitMany(ctx, agentID, key, []string{id}, true, timeout)
	if err != nil {
		return Handoff{}, "", err
	}
	return res[0].Handoff, res[0].Reply, nil
}

// WaitMany blocks until any (when anyDone is true) or all of the given
// handoffs finish, need the user, or end, or until timeout (ADR 0028).
// Uses an event signal channel so it wakes immediately when a handoff changes.
func (r *Registry) WaitMany(ctx context.Context, agentID, key string, ids []string, anyDone bool, timeout time.Duration) ([]WaitResult, error) {
	r.loadHandoffs(ctx)
	var clean []string
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id != "" && !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return nil, fmt.Errorf("%w: at least one handoff id is required", errs.BadRequest)
	}
	timeout = min(max(timeout, time.Second), maxWait)
	deadline := time.Now().Add(timeout)
	asked := map[string]time.Time{} // since when each handoff has a question
	waiting := false
	defer func() {
		if waiting {
			r.stopWaitingMany(context.WithoutCancel(ctx), agentID, clean)
		}
	}()
	for {
		// Capture the signal channel BEFORE inspecting state so no wakeup is missed.
		sig := r.handoffSignal()

		r.mu.Lock()
		caller, x, err := r.teamCaller(ctx, agentID, key)
		var projRoot string
		got := make([]Handoff, len(clean))
		missing := ""
		ready := 0
		if err == nil {
			if p, perr := r.d.Store.GetProject(ctx, x.ProjectID); perr == nil {
				projRoot = p.Root
			}
			for idx, id := range clean {
				found := false
				for _, o := range r.handoffs {
					if o.ID == id && o.Session == x.ID {
						r.settleHandoff(ctx, o, x.Team.Paused)
						got[idx], found = *o, true
						question := o.State == HandNeeds && o.Reason == ReasonQuestion
						if !question {
							delete(asked, id)
						} else if asked[id].IsZero() {
							asked[id] = time.Now()
						}
						if !o.open() || (!x.Team.Paused && o.State == HandNeeds && (!question || time.Since(asked[id]) >= r.questionGrace())) {
							ready++
						}
						break
					}
				}
				if !found {
					missing = id
					break
				}
			}
		}
		r.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if missing != "" {
			return nil, fmt.Errorf("%w: no handoff %s in this team", errs.NotFound, missing)
		}
		done := (anyDone && ready > 0) || (!anyDone && ready == len(clean)) || !time.Now().Before(deadline)
		if done {
			out := make([]WaitResult, len(got))
			type metaUpdate struct {
				files      []string
				scanned    bool
				tokens     int64
				wt         *project.WorktreeInfo
				wtStat     string
				gateAlerts []string
				hasGate    bool
			}
			updates := map[string]metaUpdate{}
			for i, h := range got {
				reply := ""
				if h.State == HandDone {
					var touched []string
					reply, touched = r.turnOutcome(ctx, h, projRoot)
					var u metaUpdate
					if h.Device == "" && h.To != "" {
						h.Files = touched
						u.files, u.scanned = touched, true
						if h.Tokens == 0 {
							if d := r.agentTotalTokens(ctx, h.To) - h.startTokens; d > 0 {
								h.Tokens, u.tokens = d, d
							}
						}
					}
					if h.Worktree != "" && projRoot != "" {
						if info, err := project.WorktreeStatus(ctx, projRoot, h.Worktree); err == nil {
							h.WTCommits, h.WTDirty, h.WTStat = info.Commits, info.Dirty, info.Stat
							u.wt = &info
						}
					}
					if h.Device == "" {
						workDir := projRoot
						if h.To != "" {
							if ag, aerr := r.d.Store.GetAgent(ctx, h.To); aerr == nil && ag.Cwd != "" {
								workDir = ag.Cwd
							}
						}
						owns := ""
						if x.Team != nil {
							if m, ok := x.Team.Member(h.Role); ok {
								owns = m.Owns
							}
						}
						gate := board.CheckDiffGate(ctx, workDir, owns)
						if h.WTStat == "" && gate.Summary() != "" {
							h.WTStat = gate.Summary()
							u.wtStat = h.WTStat
						}
						var alerts []string
						for _, hi := range gate.HardIssues {
							alerts = append(alerts, "BLOCKER: "+hi)
						}
						alerts = append(alerts, gate.Warnings...)
						h.GateAlerts = alerts
						u.gateAlerts, u.hasGate = alerts, true
					}
					if u.scanned || u.wt != nil || u.hasGate || u.wtStat != "" {
						updates[h.ID] = u
					}
				}
				out[i] = WaitResult{Handoff: h, Reply: reply}
			}
			if len(updates) > 0 {
				var toSave []Handoff
				r.mu.Lock()
				r.hset(func() {
					for _, o := range r.handoffs {
						u, ok := updates[o.ID]
						if !ok {
							continue
						}
						if u.scanned {
							o.Files, o.filesScanned = u.files, true
						}
						if u.tokens > 0 && o.Tokens == 0 {
							o.Tokens = u.tokens
						}
						if u.wt != nil {
							o.WTCommits, o.WTDirty, o.WTStat = u.wt.Commits, u.wt.Dirty, u.wt.Stat
						} else if u.wtStat != "" && o.WTStat == "" {
							o.WTStat = u.wtStat
						}
						if u.hasGate {
							o.GateAlerts = slices.Clone(u.gateAlerts)
						}
						toSave = append(toSave, *o)
					}
				})
				r.publish(ctx, EventUpdated, x.ID)
				r.mu.Unlock()
				for _, s := range toSave {
					r.saveHandoff(ctx, s)
				}
			}
			return out, nil
		}
		if !waiting {
			waiting = true
			r.startWaitingMany(ctx, caller.ID, x.ID, clean)
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			continue
		}
		tick := min(rem, 5*time.Second)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-sig:
		case <-time.After(tick):
		}
	}
}

func (r *Registry) questionGrace() time.Duration {
	if r.grace != 0 {
		return r.grace
	}
	return questionGrace
}

// resolveTeamWorktree maps a handoff ID, agent ID/short-ID, or worktree name
// within session x to the worktree name and the role that owns it.
func (r *Registry) resolveTeamWorktree(ctx context.Context, x store.Session, target string) (wt, role string, err error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", "", fmt.Errorf("%w: target handoff, agent, or worktree is required", errs.BadRequest)
	}
	for _, h := range r.handoffs {
		if h.Session == x.ID && h.ID == target {
			if h.Worktree == "" {
				return "", h.Role, fmt.Errorf("%w: handoff %s did not run in a worktree", errs.Conflict, target)
			}
			return h.Worktree, h.Role, nil
		}
	}
	if agents, aerr := r.d.Store.ListAgents(ctx, x.ID); aerr == nil {
		for _, a := range agents {
			if a.ID == target || (len(target) >= 6 && strings.HasSuffix(a.ID, strings.ToUpper(target))) {
				if a.Worktree == "" {
					return "", a.Role, fmt.Errorf("%w: agent %s is not in a worktree", errs.Conflict, target)
				}
				return a.Worktree, a.Role, nil
			}
		}
		for _, a := range agents {
			if a.Worktree == target {
				return a.Worktree, a.Role, nil
			}
		}
	}
	for _, h := range r.handoffs {
		if h.Session == x.ID && h.Worktree == target {
			return h.Worktree, h.Role, nil
		}
	}
	return target, "", nil
}

// TeamDiff returns the git diff of a team worktree (or main checkout when
// target is empty), or a snapshot file-change summary when the project does
// not use git (ADR 0028).
func (r *Registry) TeamDiff(ctx context.Context, agentID, key, target, relPath string) (project.DiffResult, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	_, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		r.mu.Unlock()
		return project.DiffResult{}, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		r.mu.Unlock()
		return project.DiffResult{}, err
	}
	target = strings.TrimSpace(target)
	_, gitErr := os.Stat(filepath.Join(proj.Root, ".git"))
	hasGit := gitErr == nil

	if !hasGit {
		// Non-git project: fall back to observe-only disk snapshot changes.
		var base files.Snapshot
		if target != "" {
			for _, h := range r.handoffs {
				if h.Session == x.ID && h.ID == target && !h.startSnap.Empty() {
					base = h.startSnap
					break
				}
			}
		}
		if base.Empty() {
			r.hmu.Lock()
			base = r.sessionSnaps[x.ID]
			r.hmu.Unlock()
		}
		r.mu.Unlock()
		return snapshotDiffResult(proj.Root, base, relPath)
	}

	if target == "" {
		r.mu.Unlock()
		return project.Diff(ctx, proj.Root, "", relPath)
	}
	wt, _, err := r.resolveTeamWorktree(ctx, x, target)
	r.mu.Unlock()
	if err != nil {
		return project.DiffResult{}, err
	}
	return project.Diff(ctx, proj.Root, wt, relPath)
}

func (r *Registry) ensureSessionSnap(sessionID string, snap files.Snapshot) {
	if snap.Empty() {
		return
	}
	r.hmu.Lock()
	if r.sessionSnaps == nil {
		r.sessionSnaps = map[string]files.Snapshot{}
	}
	if r.sessionSnaps[sessionID].Empty() {
		r.sessionSnaps[sessionID] = snap
	}
	r.hmu.Unlock()
}

func snapshotDiffResult(root string, base files.Snapshot, relPath string) (project.DiffResult, error) {
	res := project.DiffResult{Branch: "(no git)", Base: "snapshot", Files: []project.DiffFile{}}
	filterPrefix := ""
	if strings.TrimSpace(relPath) != "" {
		abs, err := files.Resolve(root, relPath)
		if err != nil {
			return res, err
		}
		if rel, err := filepath.Rel(root, abs); err == nil {
			filterPrefix = filepath.ToSlash(rel)
		}
	}
	if base.Empty() {
		return res, nil
	}
	curr := files.TakeSnapshot(root)
	for _, ch := range files.DiffSnapshot(base, curr) {
		if ch.Kind == "dir" {
			continue
		}
		if filterPrefix != "" && filterPrefix != "." && ch.Path != filterPrefix && !strings.HasPrefix(ch.Path, filterPrefix+"/") {
			continue
		}
		res.Files = append(res.Files, project.DiffFile{Path: ch.Path, Status: ch.Status})
	}
	return res, nil
}

// TeamMerge merges a team worker's git worktree branch back into the main
// checkout, running deterministic `.tofu/checks/` inside the worktree first.
func (r *Registry) TeamMerge(ctx context.Context, agentID, key, target string, removeAfter bool) (project.MergeResult, error) {
	return r.TeamMergeWithOpts(ctx, agentID, key, target, removeAfter, false)
}

// TeamMergeWithOpts merges a team worker's git worktree branch back into the
// main checkout. Unless skipChecks is explicitly set, `.tofu/checks/` runs
// automatically inside the worktree before merging (ADR 0038).
func (r *Registry) TeamMergeWithOpts(ctx context.Context, agentID, key, target string, removeAfter, skipChecks bool) (project.MergeResult, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		r.mu.Unlock()
		return project.MergeResult{}, err
	}
	if len(x.Team.Reports(from.Role)) == 0 {
		r.mu.Unlock()
		return project.MergeResult{}, fmt.Errorf("%w: only a lead or the orchestrator can merge worktrees", errs.Forbidden)
	}
	if x.Team.Paused {
		r.mu.Unlock()
		return project.MergeResult{}, fmt.Errorf("%w: team is paused by the user; wait until they resume", errs.Conflict)
	}
	wt, role, err := r.resolveTeamWorktree(ctx, x, target)
	if err != nil {
		r.mu.Unlock()
		return project.MergeResult{}, err
	}
	if role != "" && from.Role != store.Orchestrator {
		if m, ok := x.Team.Member(role); !ok || m.Lead() != from.Role {
			r.mu.Unlock()
			return project.MergeResult{}, fmt.Errorf("%w: only its lead or the orchestrator can merge %s's worktree", errs.Forbidden, role)
		}
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		r.mu.Unlock()
		return project.MergeResult{}, err
	}
	if removeAfter {
		if live, lerr := r.d.Store.ListLiveAgents(ctx); lerr == nil {
			for _, a := range live {
				if ax, serr := r.d.Store.GetSession(ctx, a.SessionID); serr == nil && ax.ProjectID == proj.ID && a.Worktree == wt {
					r.mu.Unlock()
					return project.MergeResult{}, fmt.Errorf("%w: agent %s is still running in worktree %s; run `tofu team stop %s` first or omit --remove", errs.Conflict, Short(a.ID), wt, Short(a.ID))
				}
			}
		}
	}
	r.mu.Unlock()

	info, err := project.WorktreeStatus(ctx, proj.Root, wt)
	if err != nil {
		return project.MergeResult{}, err
	}
	if info.Dirty > 0 {
		who := role
		if who == "" {
			who = "worker"
		}
		return project.MergeResult{}, fmt.Errorf("%w: worktree %s has %d uncommitted file(s); ask the %s to commit its changes first", errs.Conflict, wt, info.Dirty, who)
	}
	if !skipChecks {
		if wtPath, werr := project.WorktreePath(proj.Root, wt); werr == nil {
			rep, cerr := board.RunChecks(ctx, proj.Root, wtPath, "")
			if cerr != nil {
				return project.MergeResult{}, cerr
			}
			if !rep.Passed {
				_, tail := rep.FailureSummary()
				return project.MergeResult{}, fmt.Errorf("%w: merge blocked by .tofu/checks/ in worktree %s (fix or pass --skip-checks):\n%s", errs.Conflict, wt, tail)
			}
		}
	}
	res, err := project.MergeWorktree(ctx, proj.Root, wt, removeAfter)
	if err == nil {
		r.AutoSettleMergedWorktree(ctx, proj.ID, wt)
	}
	return res, err
}

// startWaitingMany marks agent as blocked in `tofu team wait` for handoffs,
// so clients show it waiting instead of working. It changes no state.
func (r *Registry) startWaitingMany(ctx context.Context, agent, session string, ids []string) {
	r.hmu.Lock()
	r.waits[agent] = append(r.waits[agent], ids...)
	r.hmu.Unlock()
	r.publish(ctx, EventUpdated, session)
}

// stopWaitingMany undoes one startWaitingMany.
func (r *Registry) stopWaitingMany(ctx context.Context, agent string, ids []string) {
	r.hmu.Lock()
	w := r.waits[agent]
	for _, id := range ids {
		if i := slices.Index(w, id); i >= 0 {
			w = slices.Delete(w, i, i+1)
		}
	}
	if len(w) == 0 {
		delete(r.waits, agent)
	} else {
		r.waits[agent] = w
	}
	r.hmu.Unlock()
	if a, err := r.d.Store.GetAgent(ctx, agent); err == nil {
		r.publish(ctx, EventUpdated, a.SessionID)
	}
}

// waitingFor lists the roles of the handoffs agent waits for, once each.
func (r *Registry) waitingFor(agent string, hs []Handoff) []string {
	r.hmu.Lock()
	ids := slices.Clone(r.waits[agent])
	r.hmu.Unlock()
	var roles []string
	for _, id := range ids {
		for _, h := range hs {
			if h.ID == id && !slices.Contains(roles, h.Role) {
				roles = append(roles, h.Role)
			}
		}
	}
	return roles
}

// UpdateTeam replaces the org chart of an orchestra session (live or ended,
// e.g. before resuming it). `renames` maps old role names to new ones so
// agents and handoffs follow a renamed role. Live ACP agents whose role spec
// changed hot-apply model, effort, and permissions immediately; removed roles'
// workers are stopped; and when applyLive is true, live PTY (or changed-kind)
// agents whose spec drifted are relayed in place keeping worktree & context.
func (r *Registry) UpdateTeam(ctx context.Context, sessionRef string, team store.Team, renames map[string]string, applyLive ...bool) (View, error) {
	r.loadHandoffs(ctx)
	if err := r.checkTeam(&team); err != nil {
		return View{}, err
	}
	apply := len(applyLive) > 0 && applyLive[0]
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return View{}, err
	}
	if x.Team == nil {
		return View{}, fmt.Errorf("%w: this session has no team", errs.Conflict)
	}
	if len(renames) > 0 {
		agents, err := r.d.Store.ListAgents(ctx, x.ID)
		if err != nil {
			return View{}, err
		}
		for _, a := range agents {
			if a.Role == "" || a.Role == store.Orchestrator {
				continue
			}
			if next, ok := renames[a.Role]; ok && next != "" && next != a.Role {
				if _, exists := team.Member(next); exists {
					a.Role = next
					if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
						return View{}, err
					}
				}
			}
		}
		var renamedHandoffs []Handoff
		r.hset(func() {
			for _, h := range r.handoffs {
				if h.Session != x.ID {
					continue
				}
				changed := false
				if next, ok := renames[h.Role]; ok && next != "" {
					h.Role, changed = next, true
				}
				if next, ok := renames[h.By]; ok && next != "" {
					h.By, changed = next, true
				}
				if changed {
					renamedHandoffs = append(renamedHandoffs, *h)
				}
			}
		})
		for _, h := range renamedHandoffs {
			r.saveHandoff(ctx, h)
		}
	}
	team.Paused = x.Team.Paused
	x.Team = &team
	x.UpdatedAt = r.d.Now().Unix()
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return View{}, err
	}
	if x.EndedAt == 0 {
		r.syncLiveTeamLocked(ctx, x, team, apply)
	}
	r.publish(ctx, EventUpdated, x.ID)
	return r.viewOf(ctx, x)
}

func (r *Registry) syncLiveTeamLocked(ctx context.Context, x store.Session, team store.Team, applyPTY bool) {
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return
	}
	now := r.d.Now().Unix()
	for _, a := range agents {
		if a.EndedAt != 0 || a.Role == "" || a.Kind == "shell" {
			continue
		}
		m, exists := team.Member(a.Role)
		if !exists {
			if a.Role == store.Orchestrator {
				continue
			}
			// Role was removed from the live orchestra: cancel open handoffs and stop worker.
			var canceled []Handoff
			r.hset(func() {
				for _, h := range r.handoffs {
					if h.Session == x.ID && (h.To == a.ID || h.Role == a.Role) && h.open() {
						h.State, h.DoneAt = HandCanceled, now
						canceled = append(canceled, *h)
					}
				}
			})
			for _, h := range canceled {
				r.saveHandoff(ctx, h)
			}
			if err := r.killAgentLocked(ctx, a); err != nil {
				slog.Warn("stop removed team worker", "agent", a.ID, "role", a.Role, "err", err)
			}
			continue
		}

		// Apply StopPct / WeekStopPct changes immediately on live workers.
		stopChanged := (a.StopPct == nil) != (m.StopPct == nil) || (a.StopPct != nil && m.StopPct != nil && *a.StopPct != *m.StopPct)
		weekStopChanged := (a.WeekStopPct == nil) != (m.WeekStopPct == nil) || (a.WeekStopPct != nil && m.WeekStopPct != nil && *a.WeekStopPct != *m.WeekStopPct)
		if stopChanged || weekStopChanged {
			a.StopPct = m.StopPct
			a.WeekStopPct = m.WeekStopPct
			a.UpdatedAt = now
			_ = r.d.Store.UpdateAgent(ctx, a)
		}

		curMode := r.modeOf(ctx, a)
		wantEffort := specEffort(m.Kind, m.Model, m.Effort)
		kindChanged := a.Kind != m.Kind
		specChanged := a.Model != m.Model || a.Effort != wantEffort || curMode != m.Mode

		// Live ACP worker with same provider: hot-switch model, effort, and permissions in ~30 ms!
		if !kindChanged && a.Runtime == settings.RuntimeACP && specChanged {
			mm, me, mMode := m.Model, m.Effort, m.Mode
			if err := r.setACPConfigLocked(ctx, &a, &mm, &me, &mMode); err != nil {
				slog.Warn("live acp team sync failed", "agent", a.ID, "role", a.Role, "err", err)
			} else {
				a.UpdatedAt = now
				_ = r.d.Store.UpdateAgent(ctx, a)
			}
			continue
		}

		// Live PTY worker (or changed provider kind): relay seamlessly when user opted in.
		if applyPTY && (kindChanged || specChanged) {
			cand := settings.FallbackTarget{
				Kind:   m.Kind,
				Model:  m.Model,
				Effort: m.Effort,
				Mode:   m.Mode,
			}
			if _, err := r.executeRelayLocked(ctx, x, a, cand, "team role updated live", false); err != nil {
				slog.Warn("live pty team relay failed", "agent", a.ID, "role", a.Role, "err", err)
			}
		}
	}
}

// SpawnTeamRole starts a live worker agent directly for a role defined in the
// session's team (respecting role Max and inheriting its spec/worktree/brief).
func (r *Registry) SpawnTeamRole(ctx context.Context, sessionRef, role string) (store.Agent, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" || role == store.Orchestrator {
		return store.Agent{}, fmt.Errorf("%w: choose a worker role to start", errs.BadRequest)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.Agent{}, err
	}
	if x.EndedAt != 0 {
		return store.Agent{}, fmt.Errorf("%w: session has ended", errs.Conflict)
	}
	if x.Team == nil {
		return store.Agent{}, fmt.Errorf("%w: this session has no team", errs.Conflict)
	}
	m, ok := x.Team.Member(role)
	if !ok {
		return store.Agent{}, fmt.Errorf("%w: role %q is not in this team", errs.NotFound, role)
	}
	if err := r.checkKind(m.Kind); err != nil {
		return store.Agent{}, err
	}
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return store.Agent{}, err
	}
	liveCount := 0
	for _, a := range agents {
		if a.EndedAt == 0 && a.Role == role {
			liveCount++
		}
	}
	capN := m.Max
	if capN <= 0 {
		capN = 1
	}
	if liveCount >= capN {
		return store.Agent{}, fmt.Errorf("%w: role %q already has %d live worker(s) (max %d)", errs.Conflict, role, liveCount, capN)
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return store.Agent{}, err
	}
	mode := m.Mode
	if mode == "" && x.Factory != nil && x.Factory.Enabled && (m.Kind == "claude" || m.Kind == "agy" || m.Kind == "codex") {
		mode = "bypass"
	}
	wt := ""
	if m.Worktree && proj.VCS == "git" {
		wt = roleWorktreeName(m.Role, Short(NewULID(r.d.Now())))
	}
	a, err := r.addAgentLocked(ctx, x, proj, AddOpts{
		Kind:     m.Kind,
		Model:    m.Model,
		Effort:   m.Effort,
		Mode:     mode,
		Role:     m.Role,
		Brief:    m.Brief,
		Worktree:    wt,
		WarnPct:     m.WarnPct,
		StopPct:     m.StopPct,
		WeekWarnPct: m.WeekWarnPct,
		WeekStopPct: m.WeekStopPct,
	})
	if err != nil {
		return store.Agent{}, err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return r.fill(ctx, a)
}

// isTeamPaused reports whether sessionID has a team that is currently paused.
func (r *Registry) isTeamPaused(ctx context.Context, sessionID string) bool {
	x, err := r.d.Store.GetSession(ctx, sessionID)
	return err == nil && x.Team != nil && x.Team.Paused
}

// SetTeamPaused toggles soft pause on an orchestra session. While paused,
// running agents may finish their current turn peacefully, `tofu team wait`
// holds without closing active handoffs, and new delegations are queued in
// HandPaused until the user resumes.
func (r *Registry) SetTeamPaused(ctx context.Context, sessionRef string, paused bool) (View, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return View{}, err
	}
	if x.Team == nil {
		return View{}, fmt.Errorf("%w: this session has no team", errs.Conflict)
	}
	if x.Team.Paused == paused {
		return r.viewOf(ctx, x)
	}
	t := *x.Team
	t.Paused = paused
	x.Team = &t
	x.UpdatedAt = r.d.Now().Unix()
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return View{}, err
	}
	if !paused {
		// 1. Release queued HandPaused handoffs.
		for _, h := range r.handoffs {
			if h.Session != x.ID || h.State != HandPaused {
				continue
			}
			if h.Kind == "claude" && !x.Team.ClaudeAuto {
				r.hset(func() { h.State = HandApproval })
				r.saveHandoff(ctx, *h)
				continue
			}
			m, ok := x.Team.Member(h.Role)
			if !ok {
				r.hset(func() { h.State, h.DoneAt = HandCanceled, r.d.Now().Unix() })
				r.saveHandoff(ctx, *h)
				continue
			}
			if h.To != "" {
				if a, err := r.d.Store.GetAgent(ctx, h.To); err != nil || a.EndedAt != 0 {
					r.hset(func() { h.To = "" })
				}
			}
			if err := r.deliverLocked(ctx, x, h, m); err != nil {
				slog.Warn("deliver paused handoff on resume", "handoff", h.ID, "err", err)
				continue
			}
			r.saveHandoff(ctx, *h)
		}
		// 2. Deliver any queued tasks held by giveTask during pause.
		if agents, err := r.d.Store.ListAgents(ctx, x.ID); err == nil {
			for _, a := range agents {
				if a.EndedAt == 0 && a.State == StateIdle {
					r.giveTask(a)
				}
			}
		}
		// 3. Settle open handoffs whose workers finished while paused.
		for _, h := range r.handoffs {
			if h.Session == x.ID && h.open() {
				r.settleHandoff(ctx, h, false)
			}
		}
		r.hset(func() {})
	}
	r.publish(ctx, EventUpdated, x.ID)
	return r.viewOf(ctx, x)
}

// ClearMember types /clear into an idle agent of the team that its lead (or
// the orchestrator) wants to reset for a clean context without restarting it
// (ADR 0028).
func (r *Registry) ClearMember(ctx context.Context, agentID, key, target string) error {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	var a store.Agent
	if err == nil && x.Team.Paused {
		err = fmt.Errorf("%w: team is paused by the user; wait until they resume", errs.Conflict)
	}
	if err == nil {
		a, err = r.Agent(ctx, x.ID, target)
		if err == nil && (a.Role == "" || a.ID == from.ID || a.EndedAt != 0) {
			err = fmt.Errorf("%w: it can clear only another running agent of its team", errs.Forbidden)
		}
		if m, _ := x.Team.Member(a.Role); err == nil && from.Role != store.Orchestrator && m.Lead() != from.Role {
			err = fmt.Errorf("%w: only its lead or the orchestrator clears an agent", errs.Forbidden)
		}
		if err == nil && !supportsClear(a.Kind) {
			err = fmt.Errorf("%w: %s does not support clearing context (only claude and agy)", errs.BadRequest, a.Kind)
		}
		if err == nil && (a.State != StateIdle || slices.ContainsFunc(r.handoffs, func(h *Handoff) bool { return h.To == a.ID && h.open() })) {
			err = fmt.Errorf("%w: %s is busy; wait for it to finish before clearing", errs.Conflict, target)
		}
		if err == nil {
			err = r.refused(ctx, a)
		}
	}
	r.mu.Unlock()
	if err != nil {
		return err
	}
	return r.Input(ctx, x.ID, a.ID, "/clear", true)
}

// AddTeamNote pins a short contract, asset path, or decision on the session's
// shared team board (available to any live member of the team).
func (r *Registry) AddTeamNote(ctx context.Context, agentID, key, text string) (store.TeamNote, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxTeamNoteLen {
		return store.TeamNote{}, fmt.Errorf("%w: note must be 1 to %d characters", errs.BadRequest, maxTeamNoteLen)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		return store.TeamNote{}, err
	}
	return r.addNoteLocked(ctx, x.ID, from.Role, text)
}

// DeleteTeamNote removes a note from the session's shared board. The author,
// the orchestrator, or the author's direct lead may delete it.
func (r *Registry) DeleteTeamNote(ctx context.Context, agentID, key, noteID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		return err
	}
	n, err := r.d.Store.GetTeamNote(ctx, x.ID, noteID)
	if err != nil {
		return err
	}
	if from.Role != store.Orchestrator && n.By != from.Role {
		m, ok := x.Team.Member(n.By)
		if !ok || m.Lead() != from.Role {
			return fmt.Errorf("%w: only its author, their lead, or the orchestrator can delete this note", errs.Forbidden)
		}
	}
	if err := r.d.Store.DeleteTeamNote(ctx, x.ID, noteID); err != nil {
		return err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return nil
}

// AddSessionNote lets the user pin a note on a team session's shared board.
func (r *Registry) AddSessionNote(ctx context.Context, sessionRef, text string) (store.TeamNote, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxTeamNoteLen {
		return store.TeamNote{}, fmt.Errorf("%w: note must be 1 to %d characters", errs.BadRequest, maxTeamNoteLen)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.TeamNote{}, err
	}
	if x.Team == nil {
		return store.TeamNote{}, fmt.Errorf("%w: this session has no team", errs.Conflict)
	}
	return r.addNoteLocked(ctx, x.ID, "user", text)
}

// DeleteSessionNote lets the user remove a note from a team session's board.
func (r *Registry) DeleteSessionNote(ctx context.Context, sessionRef, noteID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return err
	}
	if err := r.d.Store.DeleteTeamNote(ctx, x.ID, noteID); err != nil {
		return err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return nil
}

func (r *Registry) addNoteLocked(ctx context.Context, sessionID, by, text string) (store.TeamNote, error) {
	existing, err := r.d.Store.ListTeamNotes(ctx, sessionID, maxTeamNotes+1)
	if err != nil {
		return store.TeamNote{}, err
	}
	if len(existing) >= maxTeamNotes {
		return store.TeamNote{}, fmt.Errorf("%w: shared board is full (%d notes max); remove old notes first", errs.Conflict, maxTeamNotes)
	}
	now := r.d.Now()
	n := store.TeamNote{
		ID:      "n-" + strings.ToLower(NewULID(now)[16:]),
		Session: sessionID,
		By:      by,
		Text:    text,
		At:      now.Unix(),
	}
	if err := r.d.Store.AddTeamNote(ctx, n); err != nil {
		return store.TeamNote{}, err
	}
	r.publish(ctx, EventUpdated, sessionID)
	return n, nil
}

// StopMember ends an agent of the team that its lead (or the orchestrator)
// no longer needs.
func (r *Registry) StopMember(ctx context.Context, agentID, key, target string) error {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	var a store.Agent
	if err == nil && x.Team.Paused {
		err = fmt.Errorf("%w: team is paused by the user; wait until they resume", errs.Conflict)
	}
	if err == nil {
		a, err = r.Agent(ctx, x.ID, target)
		if err == nil && (a.Role == "" || a.ID == from.ID) {
			err = fmt.Errorf("%w: it can stop only the other agents of its team", errs.Forbidden)
		}
		if m, _ := x.Team.Member(a.Role); err == nil && from.Role != store.Orchestrator && m.Lead() != from.Role {
			err = fmt.Errorf("%w: only its lead or the orchestrator stops an agent", errs.Forbidden)
		}
	}
	r.mu.Unlock()
	if err != nil {
		return err
	}
	_, err = r.KillAgent(ctx, x.ID, a.ID)
	return err
}

// FirstMessage is what a new agent of a role is told: the role's brief,
// then the task. Agents already running get the task alone.
func FirstMessage(m store.Member, task string) string {
	if m.Brief == "" {
		return task
	}
	return m.Brief + "\n\n" + task
}

// reportNames lists the roles that report to role, for error messages.
func reportNames(t *store.Team, role string) string {
	var names []string
	for _, m := range t.Reports(role) {
		names = append(names, m.Role)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// settleHandoff moves a handoff along with its agent's state. When paused is
// true (soft pause by the user), an active handoff is never closed as HandDone
// so the user can stop and converse with the worker without waking waiters.
func (r *Registry) settleHandoff(ctx context.Context, h *Handoff, paused bool) {
	if !h.open() || h.State == HandApproval || h.State == HandPaused || h.Device != "" || h.To == "" {
		return
	}
	a, err := r.d.Store.GetAgent(ctx, h.To)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return
	}
	_, pendingTask := r.tasks[a.ID]
	_, clearing := r.clearing[a.ID]
	if a.State == StateWorking && !clearing {
		delete(r.dispatching, a.ID)
	}
	pending := pendingTask || clearing || r.dispatching[a.ID]
	now := r.d.Now().Unix()
	var doneTokens int64
	completable := h.State == HandWorking || (h.State == HandNeeds && h.Reason != ReasonBudget)
	if !paused && err == nil && a.EndedAt == 0 && a.State == StateIdle && !pending && completable {
		if d := r.agentTotalTokens(ctx, a.ID) - h.startTokens; d > 0 {
			doneTokens = d
		}
	}
	prevState, prevReason := h.State, h.Reason
	var snapshot Handoff
	changed := false
	r.hmu.Lock()
	switch {
	case err != nil || a.EndedAt != 0 || a.State == StateError:
		h.State, h.Reason, h.DoneAt = HandEnded, "", now
	case a.State == StateWorking && !clearing:
		h.State, h.Reason = HandWorking, ""
	case a.State == StateNeedsInput && !clearing:
		h.State, h.Reason = HandNeeds, ReasonQuestion
	case a.State == StateOverLimit:
		h.State, h.Reason = HandNeeds, ReasonBudget
	case a.State == StateAuthRequired:
		h.State, h.Reason = HandNeeds, ReasonAuth
	case !paused && a.State == StateIdle && !pending && completable:
		h.State, h.Reason, h.DoneAt = HandDone, "", now
		if doneTokens > 0 {
			h.Tokens = doneTokens
		}
	case !paused && a.State == StateIdle && !pending && h.State == HandStarting:
		h.State = HandSent // its task was typed in
	}
	if h.State != prevState || h.Reason != prevReason {
		changed = true
		snapshot = *h
		r.wakeWaitersLocked()
	}
	r.hmu.Unlock()
	if changed {
		r.saveHandoff(ctx, snapshot)
	}
}

// teamMoved follows an agent's handoffs when its state changes.
func (r *Registry) teamMoved(ctx context.Context, a store.Agent) {
	paused := r.isTeamPaused(ctx, a.SessionID)
	for _, h := range r.handoffs {
		if h.To == a.ID {
			r.settleHandoff(ctx, h, paused)
		}
	}
}

// agentTotalTokens sums all recorded tokens for an agent (and its subagents).
func (r *Registry) agentTotalTokens(ctx context.Context, agentID string) int64 {
	rows, err := r.d.Store.AgentUsage(ctx, agentID)
	if err != nil {
		return 0
	}
	var sum int64
	for _, u := range rows {
		sum += u.Tokens.Total()
	}
	return sum
}

// turnOutcome reads what the agent said and which files it edited/wrote in its
// last turn (items after the last user message), merging observe-only disk
// snapshot changes so shell/script-generated outputs (e.g. 3D/game assets in
// non-git projects) are also captured.
func (r *Registry) turnOutcome(ctx context.Context, h Handoff, projRoot string) (string, []string) {
	if h.RemoteReply != "" {
		return h.RemoteReply, nil
	}
	var parts []string
	var touched []string
	seen := map[string]bool{}
	addFile := func(p string) {
		if p != "" && !seen[p] && len(touched) < maxTouchedFile {
			seen[p] = true
			touched = append(touched, p)
		}
	}
	if a, err := r.d.Store.GetAgent(ctx, h.To); err == nil {
		if src, _, err := r.source(ctx, a, ""); err == nil && src.Path != "" {
			if p, err := transcript.Before(src, -1, 200); err == nil {
				for _, it := range p.Items {
					switch it.Kind {
					case agent.ItemUser:
						parts = parts[:0]
						touched = touched[:0]
						clear(seen)
					case agent.ItemText:
						parts = append(parts, it.Text)
					case agent.ItemTool:
						if it.Tool != nil && (it.Tool.Kind == "edit" || it.Tool.Kind == "write") && it.Tool.Title != "" {
							addFile(it.Tool.Title)
						}
					}
				}
			}
		}
	}
	if !h.startSnap.Empty() && projRoot != "" {
		curr := files.TakeSnapshot(projRoot)
		for _, ch := range files.DiffSnapshot(h.startSnap, curr) {
			if ch.Kind != "dir" {
				addFile(ch.Path)
			}
		}
	}
	return clip(strings.Join(parts, "\n\n"), maxReply), touched
}

func (r *Registry) handoffSignal() <-chan struct{} {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	if r.hnotify == nil {
		r.hnotify = make(chan struct{})
	}
	return r.hnotify
}

func (r *Registry) wakeWaitersLocked() {
	if r.hnotify != nil {
		close(r.hnotify)
	}
	r.hnotify = make(chan struct{})
}

// hset changes handoffs and wakes any blocked WaitMany callers; it is called
// with r.mu held. Writers hold both locks, so readers need either.
func (r *Registry) hset(f func()) {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	f()
	r.wakeWaitersLocked()
}

func (r *Registry) keepHandoff(h *Handoff) {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	r.handoffs = append(r.handoffs, h)
	for len(r.handoffs) > maxHandoffs {
		i := slices.IndexFunc(r.handoffs, func(h *Handoff) bool { return !h.open() })
		if i < 0 {
			i = 0
		}
		r.handoffs = slices.Delete(r.handoffs, i, i+1)
	}
	r.wakeWaitersLocked()
}

// handoffsOf lists a session's handoffs, newest last.
func (r *Registry) handoffsOf(session string) []Handoff {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	out := []Handoff{}
	for _, h := range r.handoffs {
		if h.Session == session {
			out = append(out, *h)
		}
	}
	return out
}

// ComposeRole is one worker role proposed in natural language by an agent via
// MCP `team_compose` (ADR 0040).
type ComposeRole struct {
	Role         string   `json:"role"`
	Kind         string   `json:"kind,omitempty"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	Mode         string   `json:"mode,omitempty"`
	Device       string   `json:"device,omitempty"`
	Owns         string   `json:"owns,omitempty"`
	Worktree     bool     `json:"worktree,omitempty"`
	Skills       []string `json:"skills,omitempty"`
	Fresh        bool     `json:"fresh,omitempty"`
	NativeAgent  bool     `json:"native_agent,omitempty"`
	Max          int      `json:"max,omitempty"`
	ReportsTo    string   `json:"reports_to,omitempty"`
	Note         string   `json:"note,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
}

// ComposeTeamOpts is the payload accepted by Registry.ComposeTeam.
type ComposeTeamOpts struct {
	Name           string        `json:"name,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	Roles          []ComposeRole `json:"roles"`
	MaxReviewLoops *int          `json:"max_review_loops,omitempty"`
	Timeout        time.Duration `json:"-"`
}

func sanitizeComposedRole(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "@")
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= 24 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func deriveRoleNote(note, instructions string) string {
	if s := strings.TrimSpace(note); s != "" {
		return clip(s, maxNote)
	}
	for _, line := range strings.Split(strings.TrimSpace(instructions), "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "-*•# "))
		if line != "" {
			return clip(line, 140)
		}
	}
	return ""
}

func cleanRoleSkills(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" || len(s) > 64 || strings.ContainsAny(s, "/\\\x00 \t\r\n") {
			continue
		}
		key := strings.ToLower(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

// ComposeTeam lets a live Solo agent (or an existing Orchestra orchestrator
// adding roles mid-session) propose a custom team in natural language. Local
// roles are validated strictly against installed CLIs; by default Tofu creates
// a pending TeamRequest for 1-click user approval in chat/Inbox (or activates
// immediately if TeamAutoStart is enabled).
func (r *Registry) ComposeTeam(ctx context.Context, agentID, key string, opts ComposeTeamOpts) (StartTeamResult, error) {
	if len(opts.Roles) == 0 {
		return StartTeamResult{}, fmt.Errorf("%w: roles must contain at least one worker role", errs.BadRequest)
	}
	reason := strings.TrimSpace(opts.Reason)
	if len(reason) > maxTeamReason {
		reason = clip(reason, maxTeamReason)
	}
	timeout := opts.Timeout
	if timeout <= 0 || timeout > maxWait {
		timeout = 5 * time.Minute
	}

	r.mu.Lock()
	caller, x, err := r.agentCallerLocked(ctx, agentID, key)
	if err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}
	if x.Team != nil && caller.Role != store.Orchestrator {
		r.mu.Unlock()
		return StartTeamResult{}, fmt.Errorf("%w: only the orchestrator can compose additional team roles", errs.Forbidden)
	}
	r.teamReqMu.RLock()
	hasPending := r.teamReqs[x.ID] != nil && r.teamReqs[x.ID].req.State == TeamReqPending
	r.teamReqMu.RUnlock()
	if hasPending {
		r.mu.Unlock()
		return StartTeamResult{}, fmt.Errorf("%w: a team proposal is already waiting for approval", errs.Conflict)
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}
	hasGit := proj.VCS == "git"
	installed := r.InstalledCodingAgents()

	callerMode := r.modeOf(ctx, caller)
	isFactory := x.Factory != nil && x.Factory.Enabled
	if callerMode == "" && isFactory {
		callerMode = "bypass"
	}
	inheritMode := func(kind, raw string) string {
		m := strings.TrimSpace(raw)
		if m != "" {
			return m
		}
		if callerMode == "" || kind == "shell" {
			return ""
		}
		if kind == "opencode" {
			if callerMode == "bypass" || callerMode == "plan" {
				return callerMode
			}
			return ""
		}
		if kind == "codex" && callerMode == "accept-edits" {
			return "auto"
		}
		if kind == "claude" || kind == "agy" || kind == "codex" {
			return callerMode
		}
		return ""
	}

	var team store.Team
	existingRoles := map[string]bool{}
	if x.Team == nil {
		name := strings.TrimSpace(opts.Name)
		if name == "" {
			name = "Custom team"
		}
		if len(name) > maxBlueprintName {
			name = clip(name, maxBlueprintName)
		}
		team = store.Team{
			Members: []store.Member{{
				Role:   store.Orchestrator,
				Kind:   caller.Kind,
				Model:  caller.Model,
				Effort: caller.Effort,
				Mode:   callerMode,
			}},
			ClaudeAuto:     callerMode == "bypass" || isFactory,
			PlanFirst:      false,
			Blueprint:      name,
			Temporary:      true,
			MaxReviewLoops: opts.MaxReviewLoops,
		}
		existingRoles[store.Orchestrator] = true
	} else {
		team = *x.Team
		team.Members = append([]store.Member(nil), x.Team.Members...)
		if opts.MaxReviewLoops != nil {
			team.MaxReviewLoops = opts.MaxReviewLoops
		}
		for _, m := range team.Members {
			existingRoles[m.Role] = true
		}
	}

	newStart := len(team.Members)
	for _, cr := range opts.Roles {
		slug := sanitizeComposedRole(cr.Role)
		if slug == "" || !roleName.MatchString(slug) {
			r.mu.Unlock()
			return StartTeamResult{}, fmt.Errorf("%w: invalid role name %q", errs.BadRequest, cr.Role)
		}
		if slug == store.Orchestrator {
			r.mu.Unlock()
			return StartTeamResult{}, fmt.Errorf("%w: role %q is reserved for the calling agent", errs.BadRequest, store.Orchestrator)
		}
		if existingRoles[slug] {
			r.mu.Unlock()
			return StartTeamResult{}, fmt.Errorf("%w: role %q already exists in this team", errs.BadRequest, slug)
		}
		existingRoles[slug] = true

		kind := strings.ToLower(strings.TrimSpace(cr.Kind))
		if kind == "" {
			kind = caller.Kind
		}
		if kind == "shell" || !isCodingAgent(kind) {
			r.mu.Unlock()
			return StartTeamResult{}, fmt.Errorf("%w: unsupported agent kind %q (installed: %s)", errs.BadRequest, kind, strings.Join(installed, ", "))
		}
		device := strings.ToLower(strings.TrimSpace(cr.Device))
		if r.isLocalDevice(device) {
			if _, ok := r.commandFor(kind); !ok {
				r.mu.Unlock()
				avail := "none"
				if len(installed) > 0 {
					avail = strings.Join(installed, ", ")
				}
				return StartTeamResult{}, fmt.Errorf("%w: agent %q is not installed on this device (installed: %s)", errs.BadRequest, kind, avail)
			}
		}

		reportsTo := sanitizeComposedRole(cr.ReportsTo)
		if reportsTo == store.Orchestrator {
			reportsTo = ""
		}
		instr := strings.TrimSpace(cr.Instructions)
		if len(instr) > maxContext {
			instr = clip(instr, maxContext)
		}
		m := store.Member{
			Role:        slug,
			Kind:        kind,
			Model:       strings.TrimSpace(cr.Model),
			Effort:      strings.TrimSpace(cr.Effort),
			Mode:        inheritMode(kind, cr.Mode),
			Device:      device,
			Owns:        strings.TrimSpace(cr.Owns),
			Worktree:    hasGit && cr.Worktree,
			Skills:      cleanRoleSkills(cr.Skills),
			Fresh:       cr.Fresh,
			NativeAgent: cr.NativeAgent,
			Max:         cr.Max,
			ReportsTo:   reportsTo,
			Note:        deriveRoleNote(cr.Note, instr),
			Context:     instr,
		}
		team.Members = append(team.Members, m)
	}

	// Build briefs after all members are in team.Members so Reports(role) sees sub-reports.
	for i := newStart; i < len(team.Members); i++ {
		team.Members[i].Brief = buildRoleBrief(team, team.Members[i], hasGit)
	}

	if err := r.checkTeam(&team); err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}

	proposalName := strings.TrimSpace(opts.Name)
	if proposalName == "" {
		if x.Team == nil {
			proposalName = team.Blueprint
		} else {
			proposalName = "Add roles to team"
		}
	}

	if r.d.TeamAutoStart != nil && r.d.TeamAutoStart() {
		if err := r.activateTempTeamLocked(ctx, &x, &caller, team); err != nil {
			r.mu.Unlock()
			return StartTeamResult{}, err
		}
		r.publish(ctx, EventUpdated, x.ID)
		r.mu.Unlock()
		return StartTeamResult{State: TeamReqApproved, Blueprint: proposalName, Team: team}, nil
	}

	now := r.d.Now()
	entry := &teamReqEntry{
		req: TeamRequest{
			ID:        NewULID(now),
			Session:   x.ID,
			Agent:     caller.ID,
			Blueprint: proposalName,
			Reason:    reason,
			Team:      team,
			State:     TeamReqPending,
			At:        now.Unix(),
		},
		done: make(chan struct{}),
	}
	r.teamReqMu.Lock()
	r.teamReqs[x.ID] = entry
	r.teamReqMu.Unlock()
	r.publish(ctx, EventUpdated, x.ID)
	r.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-entry.done:
		r.teamReqMu.RLock()
		res := StartTeamResult{State: entry.req.State, Blueprint: entry.req.Blueprint, Team: entry.req.Team}
		r.teamReqMu.RUnlock()
		return res, nil
	case <-timer.C:
		r.mu.Lock()
		r.teamReqMu.Lock()
		canceled := r.teamReqs[x.ID] == entry && entry.req.State == TeamReqPending
		if canceled {
			entry.req.State, entry.req.DoneAt = TeamReqCanceled, r.d.Now().Unix()
			delete(r.teamReqs, x.ID)
		}
		r.teamReqMu.Unlock()
		if canceled {
			r.publish(ctx, EventUpdated, x.ID)
		}
		r.mu.Unlock()
		return StartTeamResult{State: TeamReqCanceled, Blueprint: proposalName, Team: team}, nil
	case <-ctx.Done():
		r.mu.Lock()
		r.teamReqMu.Lock()
		canceled := r.teamReqs[x.ID] == entry && entry.req.State == TeamReqPending
		if canceled {
			entry.req.State, entry.req.DoneAt = TeamReqCanceled, r.d.Now().Unix()
			delete(r.teamReqs, x.ID)
		}
		r.teamReqMu.Unlock()
		if canceled {
			r.publish(ctx, EventUpdated, x.ID)
		}
		r.mu.Unlock()
		return StartTeamResult{}, ctx.Err()
	}
}
