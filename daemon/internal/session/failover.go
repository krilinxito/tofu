package session

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// onProviderPausedLocked handles Factory Mode provider failover (ADR 0031, Option A):
// when an agent hits its 5h Sleep Safe cap in a Factory session, Tofu posts a single
// system broadcast to the session Mailbox and nudges idle sibling agents on OTHER
// providers to continue independent tasks and leave review items for the Morning Report.
// It never loops or bypasses provider limits, and fires at most once per 5h window.
// Called with r.mu held.
func (r *Registry) onProviderPausedLocked(ctx context.Context, a store.Agent, reason string) {
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil || x.Factory == nil || !x.Factory.Enabled {
		return
	}
	key := x.ID + ":" + a.Kind
	if r.failoverNotified[key] {
		return
	}
	r.failoverNotified[key] = true

	role := a.Role
	if role == "" {
		role = a.Kind
	}
	window := agent.Window5h
	if strings.Contains(reason, "week") {
		window = agent.WindowWeek
	}
	resetSuffix := r.quotaResetHintLocked(ctx, a, window)

	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		slog.Debug("failover list agents", "session", x.ID, "err", err)
		return
	}
	var otherRoles []string
	var idleSiblings []store.Agent
	seenRoles := map[string]bool{}
	for _, o := range agents {
		if o.ID == a.ID || o.EndedAt != 0 || o.Kind == a.Kind || o.Kind == "shell" || o.Stopped {
			continue
		}
		oRole := o.Role
		if oRole == "" {
			oRole = o.Kind
		}
		if !seenRoles[oRole] {
			seenRoles[oRole] = true
			otherRoles = append(otherRoles, oRole)
		}
		if o.State == StateIdle {
			idleSiblings = append(idleSiblings, o)
		}
	}

	var body string
	if len(otherRoles) > 0 {
		body = fmt.Sprintf(
			"Provider paused: %s (%s) reached its limit (%s%s). Active roles (%s): continue independent tasks (`tofu tasks ready`), save decisions to `tofu mem`, and leave %s-dependent items in review for the Morning Report.",
			role, a.Kind, reason, resetSuffix, strings.Join(otherRoles, ", "), role,
		)
	} else {
		body = fmt.Sprintf(
			"Provider paused: %s (%s) reached its limit (%s%s) and is paused.",
			role, a.Kind, reason, resetSuffix,
		)
	}

	now := r.d.Now()
	msg := store.TeamMessage{
		ID:      "msg-" + Short(NewULID(now)),
		Session: x.ID,
		From:    "tofu",
		To:      "all",
		Body:    body,
		At:      now.Unix(),
	}
	if err := r.d.Store.AddTeamMessage(ctx, msg); err != nil {
		slog.Warn("failover mailbox broadcast", "session", x.ID, "err", err)
	}
	r.publish(ctx, EventUpdated, x.ID)

	// One-time nudge to idle siblings on other providers so overnight work
	// continues cleanly on independent tasks without blocking on the paused role.
	// Never nudge workers while the user has explicitly paused the team.
	if x.Team != nil && x.Team.Paused {
		return
	}
	for _, sib := range idleSiblings {
		prompt := fmt.Sprintf(
			"[Tofu Failover] %s (%s) reached its limit%s and is paused. Keep working on independent tasks that do not need %s: look for the next ready task (`task_ready`, or `tofu tasks ready`), verify your changes, save key decisions, and leave %s-dependent reviews for the Morning Report.",
			role, a.Kind, resetSuffix, role, role,
		)
		go r.dispatchFailoverPrompt(x.ID, sib.ID, prompt)
	}
}

func (r *Registry) dispatchFailoverPrompt(sessionID, agentID, prompt string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.Input(ctx, sessionID, agentID, prompt, true); err != nil {
		slog.Debug("failover sibling nudge skipped", "session", sessionID, "agent", agentID, "err", err)
	}
}

// onProviderResetLocked records in the session Mailbox that a paused provider's
// 5h window has reset so the Morning Report can offer a 1-click user-initiated
// Resume button. Strictly Option A: never auto-types into the agent or creates
// unattended 24/7 loops. Called with r.mu held.
func (r *Registry) onProviderResetLocked(ctx context.Context, a store.Agent) {
	delete(r.failoverNotified, a.SessionID+":"+a.Kind)
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil || x.Factory == nil || !x.Factory.Enabled {
		return
	}
	role := a.Role
	if role == "" {
		role = a.Kind
	}
	now := r.d.Now()
	msg := store.TeamMessage{
		ID:      "msg-" + Short(NewULID(now)),
		Session: x.ID,
		From:    "tofu",
		To:      "all",
		Body:    fmt.Sprintf("Quota reset: %s (%s) can go on: its window was renewed. Ready for user to resume review in Morning Report.", role, a.Kind),
		At:      now.Unix(),
	}
	if err := r.d.Store.AddTeamMessage(ctx, msg); err != nil {
		slog.Warn("failover reset mailbox note", "session", x.ID, "err", err)
	}
	r.publish(ctx, EventUpdated, x.ID)
}

func (r *Registry) quotaResetHintLocked(ctx context.Context, a store.Agent, window string) string {
	qs, err := r.d.Store.LatestQuota(ctx)
	if err != nil {
		return ""
	}
	now := r.d.Now().Unix()
	for _, q := range qs {
		if q.Window != window || q.Resets <= now {
			continue
		}
		if r.agentMatchesPool(a, q.Pool) {
			layout := "15:04"
			if window == agent.WindowWeek {
				layout = "Mon 15:04"
			}
			return fmt.Sprintf(", resets %s", time.Unix(q.Resets, 0).Format(layout))
		}
	}
	return ""
}
