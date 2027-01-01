package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Temporary skill-activated teams (ADR 0029): a live solo agent started by
// Tofu can ask to activate one of the user's saved blueprints on its session
// (`tofu team start <blueprint>`), becoming the orchestrator for that task,
// and tear it back down (`tofu team disband`) when done. By default Tofu asks
// the user to approve before activating the blueprint; the user may opt into
// automatic activation via Settings → Teams.

const (
	TeamReqPending  = "pending"
	TeamReqApproved = "approved"
	TeamReqRefused  = "refused"
	TeamReqCanceled = "canceled"

	maxTeamReason = 400
)

// TeamRequest is a live solo agent's request to activate a saved blueprint as
// a temporary orchestra on its session.
type TeamRequest struct {
	ID        string     `json:"id"`
	Session   string     `json:"session"`
	Agent     string     `json:"agent"`
	Blueprint string     `json:"blueprint"`
	Reason    string     `json:"reason,omitempty"`
	Team      store.Team `json:"team"`
	State     string     `json:"state"`
	At        int64      `json:"at"`
	DoneAt    int64      `json:"done_at,omitempty"`
}

// StartTeamResult is returned by StartTeam to `tofu team start`.
type StartTeamResult struct {
	State     string     `json:"state"` // approved | refused | canceled
	Blueprint string     `json:"blueprint"`
	Team      store.Team `json:"team"`
}

type teamReqEntry struct {
	req  TeamRequest
	done chan struct{}
}

func (r *Registry) pendingTeamRequest(sessionID string) *TeamRequest {
	r.teamReqMu.RLock()
	defer r.teamReqMu.RUnlock()
	e := r.teamReqs[sessionID]
	if e == nil || e.req.State != TeamReqPending {
		return nil
	}
	cp := e.req
	return &cp
}

func (r *Registry) cancelTeamReqLocked(sessionID string) {
	r.teamReqMu.Lock()
	e := r.teamReqs[sessionID]
	if e == nil || e.req.State != TeamReqPending {
		r.teamReqMu.Unlock()
		return
	}
	e.req.State, e.req.DoneAt = TeamReqCanceled, r.d.Now().Unix()
	close(e.done)
	delete(r.teamReqs, sessionID)
	r.teamReqMu.Unlock()
}

func (r *Registry) cancelTeamReqForAgentLocked(sessionID, agentID string) bool {
	r.teamReqMu.Lock()
	e := r.teamReqs[sessionID]
	if e == nil || e.req.State != TeamReqPending || e.req.Agent != agentID {
		r.teamReqMu.Unlock()
		return false
	}
	e.req.State, e.req.DoneAt = TeamReqCanceled, r.d.Now().Unix()
	close(e.done)
	delete(r.teamReqs, sessionID)
	r.teamReqMu.Unlock()
	return true
}

func (r *Registry) agentCallerLocked(ctx context.Context, agentID, key string) (store.Agent, store.Session, error) {
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if err != nil || !keyMatches(a, key) || a.EndedAt != 0 {
		return a, store.Session{}, fmt.Errorf("%w: only a live agent started by Tofu can do this", errs.Forbidden)
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return a, x, err
	}
	return a, x, nil
}

// findBlueprintLocked looks up a saved blueprint by id or case-insensitive
// name, checking this device's blueprints first and then the project's
// .tofu/blueprints folder.
func (r *Registry) findBlueprintLocked(ctx context.Context, proj store.Project, ref string) (store.Blueprint, error) {
	want := strings.TrimSpace(ref)
	if want == "" {
		return store.Blueprint{}, fmt.Errorf("%w: blueprint name is required", errs.BadRequest)
	}
	if bs, err := r.d.Store.ListBlueprints(ctx); err == nil {
		for _, b := range bs {
			if strings.EqualFold(b.ID, want) || strings.EqualFold(b.Name, want) {
				return b, nil
			}
		}
	}
	if proj.Root != "" {
		if bs, err := board.ListBlueprints(proj.Root); err == nil {
			for _, b := range bs {
				if strings.EqualFold(b.ID, want) || strings.EqualFold(b.Name, want) {
					return b, nil
				}
			}
		}
	}
	return store.Blueprint{}, fmt.Errorf("%w: blueprint %q not found", errs.NotFound, want)
}

// prepareTempTeam turns a blueprint into a temporary team led by caller.
// ClaudeAuto is always off: handoffs to Claude roles still wait for approval.
func prepareTempTeam(bp store.Blueprint, caller store.Agent, hasGit bool) store.Team {
	t := bp.Team
	t.ClaudeAuto = false
	t.PlanFirst = false
	t.Blueprint = bp.Name
	t.Temporary = true
	t.Members = append([]store.Member(nil), bp.Team.Members...)
	for i := range t.Members {
		if t.Members[i].Role == store.Orchestrator {
			t.Members[i].Kind = caller.Kind
			t.Members[i].Model = caller.Model
			t.Members[i].Effort = caller.Effort
			t.Members[i].Brief = ""
		} else {
			t.Members[i].Brief = buildRoleBrief(t, t.Members[i], hasGit)
		}
	}
	return t
}

// buildRoleBrief produces the same concise role brief as web/src/lib/team.ts
// so workers started by a temporary team receive their instructions, scope and
// delegation commands.
func buildRoleBrief(t store.Team, m store.Member, hasGit bool) string {
	lead := m.Lead()
	var lines []string
	lines = append(lines, fmt.Sprintf(
		"You are the %s in a team in Tofu. Your lead, the %s, hands you tasks. Do each one, then end your turn with a brief structured answer: files changed, test/check results, and any blockers. Avoid long recaps. Run `tofu team` (read-only) to see shared board notes and what other roles changed, and use `tofu team note \"<contract or asset path>\"` to share interfaces, dimensions, or asset paths other roles need.",
		m.Role, lead,
	))
	if owns := strings.TrimSpace(m.Owns); owns != "" {
		lines = append(lines, "", fmt.Sprintf("Your assigned paths: %s. Stay inside these paths unless your lead asks otherwise.", owns))
	}
	if hasGit && m.Worktree {
		lines = append(lines, "", "You run in your own git worktree and branch (tofu/*) so parallel work does not collide. Verify your branch before committing (pass git -C with your worktree path if your shell opens in the parent repo) and commit your changes on your branch (leaving the working tree clean) before ending your turn so your lead can diff and merge cleanly.")
	}
	if note := strings.TrimSpace(m.Note); note != "" {
		if !strings.HasSuffix(note, ".") {
			note += "."
		}
		lines = append(lines, "", "Your role: "+note)
	}
	if len(m.Skills) > 0 {
		var sk []string
		for _, s := range m.Skills {
			if s = strings.TrimSpace(s); s != "" {
				sk = append(sk, s)
			}
		}
		if len(sk) > 0 {
			lines = append(lines, "", "Follow these installed skills: "+strings.Join(sk, ", ")+".")
		}
	}
	if ctxText := strings.TrimSpace(m.Context); ctxText != "" {
		lines = append(lines, "", "My instructions for you:", ctxText)
	}
	if m.Subagents {
		lines = append(lines, "", "You may start subagents of your own for parts of your work.")
	} else {
		lines = append(lines, "", "Don't start subagents of your own: do the work yourself.")
	}
	if reports := t.Reports(m.Role); len(reports) > 0 {
		lines = append(lines, "", "You lead part of the team. Split your tasks into parts for them.")
		for _, r := range reports {
			lines = append(lines, fmt.Sprintf("- %s: %s", r.Role, r.Kind))
		}
		lines = append(lines, "", "Run `tofu team ask <role> \"<task>\"` and `tofu team wait <id>` to delegate and collect results.")
	}
	lines = append(lines, "", "---", "Your first task:")
	return strings.Join(lines, "\n")
}

func (r *Registry) activateTempTeamLocked(ctx context.Context, x *store.Session, caller *store.Agent, team store.Team) error {
	if err := r.checkTeam(&team); err != nil {
		return err
	}
	now := r.d.Now().Unix()
	x.Team = &team
	x.UpdatedAt = now
	if err := r.d.Store.UpdateSession(ctx, *x); err != nil {
		return err
	}
	if caller.Role != store.Orchestrator {
		caller.Role = store.Orchestrator
		caller.UpdatedAt = now
		return r.d.Store.UpdateAgent(ctx, *caller)
	}
	return nil
}

// StartTeam lets a live solo agent request activation of a saved blueprint as
// a temporary orchestra on its session. When TeamAutoStart is false (the
// default), this records a pending TeamRequest and waits for the user to
// approve or decline it in the UI.
func (r *Registry) StartTeam(ctx context.Context, agentID, key, blueprintRef, reason string, timeout time.Duration) (StartTeamResult, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > maxTeamReason {
		reason = reason[:maxTeamReason]
	}
	if timeout <= 0 || timeout > maxWait {
		timeout = 5 * time.Minute
	}

	r.mu.Lock()
	caller, x, err := r.agentCallerLocked(ctx, agentID, key)
	if err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}
	if x.Team != nil {
		r.mu.Unlock()
		return StartTeamResult{}, fmt.Errorf("%w: this session already has a team (%s)", errs.Conflict, x.Team.Blueprint)
	}
	r.teamReqMu.RLock()
	hasPending := r.teamReqs[x.ID] != nil && r.teamReqs[x.ID].req.State == TeamReqPending
	r.teamReqMu.RUnlock()
	if hasPending {
		r.mu.Unlock()
		return StartTeamResult{}, fmt.Errorf("%w: a team activation request is already waiting for approval", errs.Conflict)
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}
	bp, err := r.findBlueprintLocked(ctx, proj, blueprintRef)
	if err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}
	team := prepareTempTeam(bp, caller, proj.VCS == "git")
	if err := r.checkTeam(&team); err != nil {
		r.mu.Unlock()
		return StartTeamResult{}, err
	}

	if r.d.TeamAutoStart != nil && r.d.TeamAutoStart() {
		if err := r.activateTempTeamLocked(ctx, &x, &caller, team); err != nil {
			r.mu.Unlock()
			return StartTeamResult{}, err
		}
		r.publish(ctx, EventUpdated, x.ID)
		r.mu.Unlock()
		return StartTeamResult{State: TeamReqApproved, Blueprint: bp.Name, Team: team}, nil
	}

	now := r.d.Now()
	entry := &teamReqEntry{
		req: TeamRequest{
			ID:        NewULID(now),
			Session:   x.ID,
			Agent:     caller.ID,
			Blueprint: bp.Name,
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
		return StartTeamResult{State: TeamReqCanceled, Blueprint: bp.Name, Team: team}, nil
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

// ApproveTeamStart lets the user approve or decline a pending temporary team
// activation request on a session.
func (r *Registry) ApproveTeamStart(ctx context.Context, sessionRef string, approve bool) (View, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return View{}, err
	}
	r.teamReqMu.RLock()
	entry := r.teamReqs[x.ID]
	pending := entry != nil && entry.req.State == TeamReqPending
	r.teamReqMu.RUnlock()
	if !pending {
		if approve && x.Team != nil && x.Team.Temporary {
			return r.viewOf(ctx, x) // approved already, on another screen
		}
		return View{}, fmt.Errorf("%w: no pending team activation request", errs.NotFound)
	}
	if !approve {
		r.teamReqMu.Lock()
		entry.req.State, entry.req.DoneAt = TeamReqRefused, r.d.Now().Unix()
		delete(r.teamReqs, x.ID)
		r.teamReqMu.Unlock()
		close(entry.done)
		r.publish(ctx, EventUpdated, x.ID)
		return r.viewOf(ctx, x)
	}
	caller, err := r.d.Store.GetAgent(ctx, entry.req.Agent)
	if err != nil || caller.EndedAt != 0 {
		r.teamReqMu.Lock()
		entry.req.State, entry.req.DoneAt = TeamReqCanceled, r.d.Now().Unix()
		delete(r.teamReqs, x.ID)
		r.teamReqMu.Unlock()
		close(entry.done)
		r.publish(ctx, EventUpdated, x.ID)
		return View{}, fmt.Errorf("%w: the requesting agent is no longer running", errs.Conflict)
	}
	if err := r.activateTempTeamLocked(ctx, &x, &caller, entry.req.Team); err != nil {
		return View{}, err
	}
	r.teamReqMu.Lock()
	entry.req.State, entry.req.DoneAt = TeamReqApproved, r.d.Now().Unix()
	delete(r.teamReqs, x.ID)
	r.teamReqMu.Unlock()
	close(entry.done)
	r.publish(ctx, EventUpdated, x.ID)
	return r.viewOf(ctx, x)
}

// DisbandTeam lets the orchestrator of a temporary team stop its worker agents
// and return the session to solo mode (`tofu team disband`).
func (r *Registry) DisbandTeam(ctx context.Context, agentID, key string) error {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		return err
	}
	if from.Role != store.Orchestrator {
		return fmt.Errorf("%w: only the orchestrator can disband the team", errs.Forbidden)
	}
	if !x.Team.Temporary {
		return fmt.Errorf("%w: only a temporary team can be disbanded from CLI", errs.Forbidden)
	}
	return r.disbandTeamLocked(ctx, x, from.ID)
}

// DisbandSessionTeam lets the user disband a temporary team from the UI.
func (r *Registry) DisbandSessionTeam(ctx context.Context, sessionRef string) (View, error) {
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
	if !x.Team.Temporary {
		return View{}, fmt.Errorf("%w: only temporary teams can be disbanded", errs.Conflict)
	}
	if err := r.disbandTeamLocked(ctx, x, ""); err != nil {
		return View{}, err
	}
	return r.view(ctx, x.ID)
}

func (r *Registry) disbandTeamLocked(ctx context.Context, x store.Session, keepID string) error {
	now := r.d.Now().Unix()
	// Cancel any still-open handoffs so waiting calls wake cleanly.
	for _, h := range r.handoffs {
		if h.Session == x.ID && h.open() {
			r.hset(func() { h.State, h.DoneAt = HandCanceled, now })
			r.saveHandoff(ctx, *h)
		}
	}
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return err
	}
	for _, a := range agents {
		if a.Role == store.Orchestrator || (keepID != "" && a.ID == keepID) {
			if a.Role != "" {
				a.Role, a.UpdatedAt = "", now
				if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
					return err
				}
			}
			continue
		}
		if a.EndedAt == 0 && a.Role != "" {
			if err := r.killAgentLocked(ctx, a); err != nil {
				return err
			}
		}
	}
	x, err = r.d.Store.GetSession(ctx, x.ID)
	if err != nil {
		return err
	}
	x.Team = nil
	x.UpdatedAt = now
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return nil
}
