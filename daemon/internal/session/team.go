package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// A team (DESIGN §9.7, ADR 0024, ADR 0025) works by handoffs: its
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
	HandRemote   = "remote"      // ready for the user's client to relay to another device
	HandStarting = "starting"    // its agent is starting; the task goes in once ready
	HandSent     = "sent"        // typed in, not started yet
	HandWorking  = "working"     // the agent is at it
	HandDone     = "done"        // the agent finished its turn
	HandNeeds    = "needs_input" // the agent asks the user something
	HandEnded    = "ended"       // the agent was stopped or exited
	HandRefused  = "refused"     // the user said no
)

// Handoff is one task the orchestrator gave another agent of its team.
type Handoff struct {
	ID            string `json:"id"`
	Session       string `json:"session"`
	From          string `json:"from"`
	By            string `json:"by"`           // the role of From
	To            string `json:"to,omitempty"` // agent id, once there is one
	Role          string `json:"role"`
	Kind          string `json:"kind"`
	Device        string `json:"device,omitempty"`
	RemoteSession string `json:"remote_session,omitempty"`
	RemoteAgent   string `json:"remote_agent,omitempty"`
	RemoteReply   string `json:"remote_reply,omitempty"`
	Text          string `json:"text"`
	State         string `json:"state"`
	At            int64  `json:"at"`
	DoneAt        int64  `json:"done_at,omitempty"`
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
	return h.State == HandApproval || h.State == HandRemote || h.State == HandStarting || h.State == HandSent || h.State == HandWorking || h.State == HandNeeds
}

const (
	maxHandoffs = 200 // kept per daemon, oldest finished ones go first
	maxWait     = 9 * time.Minute
	maxReply    = 30_000
)

// TeamView is what `tofu team list` shows an agent of a team.
type TeamView struct {
	Me       string        `json:"me"` // the caller's role
	Team     store.Team    `json:"team"`
	Agents   []store.Agent `json:"agents"`
	Handoffs []Handoff     `json:"handoffs"`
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

// Team shows the caller its team: roles, agents and handoffs.
func (r *Registry) Team(ctx context.Context, agentID, key string) (TeamView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		return TeamView{}, err
	}
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return TeamView{}, err
	}
	live := []store.Agent{}
	for _, o := range agents {
		if o.EndedAt == 0 {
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
	return TeamView{Me: a.Role, Team: t, Agents: live, Handoffs: r.handoffsOf(x.ID)}, nil
}

// Ask hands a task to an agent of the team: an agent id, or a role, which
// takes a free agent of that role or starts one.
func (r *Registry) Ask(ctx context.Context, agentID, key, to, text string) (Handoff, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxMessage {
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
	target, m, err := r.pickTarget(ctx, x, from, strings.TrimSpace(to))
	if err != nil {
		return Handoff{}, err
	}
	now := r.d.Now()
	device := ""
	if !r.isLocalDevice(m.Device) {
		device = m.Device
	}
	h := &Handoff{
		ID: "h-" + strings.ToLower(NewULID(now)[16:]), Session: x.ID, From: from.ID, By: from.Role, To: target.ID,
		Role: m.Role, Kind: m.Kind, Device: device, Text: text, At: now.Unix(),
	}
	if h.Kind == "claude" && !x.Team.ClaudeAuto {
		h.State = HandApproval
		r.keepHandoff(h)
		r.publish(ctx, EventUpdated, x.ID)
		return *h, nil
	}
	if err := r.deliverLocked(ctx, x, h, m); err != nil {
		return Handoff{}, err
	}
	r.keepHandoff(h)
	r.publish(ctx, EventUpdated, x.ID)
	return *h, nil
}

// pickTarget finds the agent a handoff goes to; a zero agent means one of
// the role must be started.
func (r *Registry) pickTarget(ctx context.Context, x store.Session, from store.Agent, to string) (store.Agent, store.Member, error) {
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
	for _, a := range agents {
		if a.Role != m.Role || a.EndedAt != 0 {
			continue
		}
		n++
		if !busy(a.ID) && (a.State == StateIdle || a.State == StateStarting) {
			return a, m, nil
		}
	}
	// Approvals not yet given hold a place too.
	n += len(slices.DeleteFunc(slices.Clone(r.handoffs), func(h *Handoff) bool {
		return h.Session != x.ID || h.Role != m.Role || h.To != "" || !h.open()
	}))
	if n >= max(m.Max, 1) {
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
		a, err := r.addAgentLocked(ctx, x, proj, AddOpts{
			Kind: m.Kind, Model: m.Model, Effort: m.Effort, Mode: m.Mode, Role: m.Role, Brief: m.Brief, Task: h.Text,
		})
		if err != nil {
			return err
		}
		r.hset(func() { h.To, h.State = a.ID, HandStarting })
		return nil
	}
	a, err := r.d.Store.GetAgent(ctx, h.To)
	if err != nil {
		return err
	}
	if a.EndedAt != 0 {
		return fmt.Errorf("%w: that agent has ended", errs.Conflict)
	}
	r.tasks[a.ID] = h.Text
	r.hset(func() { h.State = HandSent })
	r.giveTask(a) // now if it is idle, else once it is
	return nil
}

// Approve lets a handoff waiting for the user go on (with text edited, if
// given) or refuses it.
func (r *Registry) Approve(ctx context.Context, sessionRef, id string, ok bool, text string) (Handoff, error) {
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
		return *h, fmt.Errorf("%w: it is no longer waiting for you", errs.Conflict)
	}
	defer r.publish(ctx, EventUpdated, x.ID)
	if !ok {
		r.hset(func() { h.State, h.DoneAt = HandRefused, r.d.Now().Unix() })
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
	m, _ := x.Team.Member(h.Role)
	if h.To != "" { // the agent it was for may have ended or got busy since
		if a, err := r.d.Store.GetAgent(ctx, h.To); err != nil || a.EndedAt != 0 {
			r.hset(func() { h.To = "" })
		}
	}
	if err := r.deliverLocked(ctx, x, h, m); err != nil {
		return *h, err
	}
	return *h, nil
}

// RelayHandoff updates a remote handoff's state, remote ids, and final reply
// as the user's client relays it to and from the target device (ADR 0027).
func (r *Registry) RelayHandoff(ctx context.Context, sessionRef, id string, u RelayUpdate) (Handoff, error) {
	switch u.State {
	case HandStarting, HandSent, HandWorking, HandNeeds, HandDone, HandEnded, HandRefused:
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
		if u.State == HandDone || u.State == HandEnded || u.State == HandRefused {
			h.DoneAt = r.d.Now().Unix()
		}
	})
	r.publish(ctx, EventUpdated, x.ID)
	return *h, nil
}

// Wait blocks until a handoff's agent finishes its turn, asks the user, or
// ends, or until timeout; then it returns the handoff and, when finished,
// what the agent answered.
func (r *Registry) Wait(ctx context.Context, agentID, key, id string, timeout time.Duration) (Handoff, string, error) {
	timeout = min(max(timeout, time.Second), maxWait)
	deadline := time.Now().Add(timeout)
	waiting := false
	defer func() {
		if waiting {
			r.stopWaiting(context.WithoutCancel(ctx), agentID, id)
		}
	}()
	for {
		r.mu.Lock()
		caller, x, err := r.teamCaller(ctx, agentID, key)
		var h Handoff
		found := false
		if err == nil {
			for _, o := range r.handoffs {
				if o.ID == id && o.Session == x.ID {
					r.settleHandoff(ctx, o)
					h, found = *o, true
				}
			}
		}
		r.mu.Unlock()
		if err != nil {
			return h, "", err
		}
		if !found {
			return h, "", fmt.Errorf("%w: no handoff %s in this team", errs.NotFound, id)
		}
		if !h.open() || h.State == HandNeeds || !time.Now().Before(deadline) {
			reply := ""
			if h.State == HandDone {
				reply = r.reply(ctx, h)
			}
			return h, reply, nil
		}
		if !waiting {
			waiting = true
			r.startWaiting(ctx, caller.ID, x.ID, id)
		}
		select {
		case <-ctx.Done():
			return h, "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// startWaiting marks agent as blocked in `tofu team wait` for handoff id,
// so clients show it waiting instead of working. It changes no state.
func (r *Registry) startWaiting(ctx context.Context, agent, session, id string) {
	r.hset(func() { r.waits[agent] = append(r.waits[agent], id) })
	r.publish(ctx, EventUpdated, session)
}

// stopWaiting undoes one startWaiting.
func (r *Registry) stopWaiting(ctx context.Context, agent, id string) {
	r.hset(func() {
		w := r.waits[agent]
		if i := slices.Index(w, id); i >= 0 {
			w = slices.Delete(w, i, i+1)
		}
		if len(w) == 0 {
			delete(r.waits, agent)
		} else {
			r.waits[agent] = w
		}
	})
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

// UpdateTeam updates a running orchestra session's org chart (roles, leads,
// models, instructions, policy). Optional renames maps old role names to new
// UpdateTeam replaces the org chart of an orchestra session (live or ended,
// e.g. before resuming it). `renames` maps old role names to new ones so
// agents and handoffs follow a renamed role.
func (r *Registry) UpdateTeam(ctx context.Context, sessionRef string, team store.Team, renames map[string]string) (View, error) {
	if err := r.checkTeam(&team); err != nil {
		return View{}, err
	}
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
		r.hset(func() {
			for _, h := range r.handoffs {
				if h.Session != x.ID {
					continue
				}
				if next, ok := renames[h.Role]; ok && next != "" {
					h.Role = next
				}
				if next, ok := renames[h.By]; ok && next != "" {
					h.By = next
				}
			}
		})
	}
	x.Team = &team
	x.UpdatedAt = r.d.Now().Unix()
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return View{}, err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return r.viewOf(ctx, x)
}

// StopMember ends an agent of the team that its lead (or the orchestrator)
// no longer needs.
func (r *Registry) StopMember(ctx context.Context, agentID, key, target string) error {
	r.mu.Lock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	var a store.Agent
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

// settleHandoff moves a handoff along with its agent's state.
func (r *Registry) settleHandoff(ctx context.Context, h *Handoff) {
	if !h.open() || h.State == HandApproval || h.Device != "" || h.To == "" {
		return
	}
	a, err := r.d.Store.GetAgent(ctx, h.To)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return
	}
	_, pending := r.tasks[a.ID]
	now := r.d.Now().Unix()
	r.hset(func() {
		switch {
		case err != nil || a.EndedAt != 0 || a.State == StateError:
			h.State, h.DoneAt = HandEnded, now
		case a.State == StateWorking:
			h.State = HandWorking
		case a.State == StateNeedsInput || a.State == StateAuthRequired || a.State == StateOverLimit:
			h.State = HandNeeds
		case a.State == StateIdle && !pending && (h.State == HandWorking || h.State == HandNeeds):
			h.State, h.DoneAt = HandDone, now
		case a.State == StateIdle && !pending && h.State == HandStarting:
			h.State = HandSent // its task was typed in
		}
	})
}

// teamMoved follows an agent's handoffs when its state changes.
func (r *Registry) teamMoved(ctx context.Context, a store.Agent) {
	for _, h := range r.handoffs {
		if h.To == a.ID {
			r.settleHandoff(ctx, h)
		}
	}
}

// reply is what the agent said in its last turn: its messages after the
// last thing it was told.
func (r *Registry) reply(ctx context.Context, h Handoff) string {
	if h.RemoteReply != "" {
		return h.RemoteReply
	}
	a, err := r.d.Store.GetAgent(ctx, h.To)
	if err != nil {
		return ""
	}
	src, _, err := r.source(ctx, a, "")
	if err != nil || src.Path == "" {
		return ""
	}
	p, err := transcript.Before(src, -1, 80)
	if err != nil {
		return ""
	}
	var parts []string
	for _, it := range p.Items {
		switch it.Kind {
		case agent.ItemUser:
			parts = parts[:0]
		case agent.ItemText:
			parts = append(parts, it.Text)
		}
	}
	return clip(strings.Join(parts, "\n\n"), maxReply)
}

// hset changes handoffs; it is called with r.mu held. Writers hold both
// locks, so readers need either: the team's code holds r.mu, views hmu.
func (r *Registry) hset(f func()) {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	f()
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
