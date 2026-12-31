package session

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// A team's agent that lost its context (its own /clear, whoever asked for it)
// no longer knows who it is. Its next message starts with its role again, in
// the words the user saw when the team started (ADR 0054). Always as part of a
// message, never through a hook: hooks only watch (AGENTS.md, rule 2).

const (
	clearCommand = "/clear"
	// maxGoal bounds how much of the orchestrator's first message is repeated.
	maxGoal = 8_000
	// justTold is how long after telling an agent its role a new conversation
	// can still be the one it was told in.
	justTold   = time.Minute
	taskMarker = "---\n[Task]"
	// orchestratorIs starts the client's setup text (web/src/lib/team.ts).
	orchestratorIs = "You are the orchestrator of a team in Tofu."
)

// slashCommand is one of the agent's own commands, which must come first in
// the message to work. A path such as /home/x isn't one.
var slashCommand = regexp.MustCompile(`^(/[A-Za-z][\w:-]*(\s|$)|!)`)

// identity is what tells an agent its part in its team; "" if it has none.
func (r *Registry) identity(ctx context.Context, a store.Agent) string {
	if a.Role == "" {
		return ""
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil || x.Team == nil {
		return ""
	}
	m, ok := x.Team.Member(a.Role)
	if !ok {
		return ""
	}
	if a.Role == store.Orchestrator {
		return orchestratorIdentity(x.Team, a.Task)
	}
	return strings.ReplaceAll(strings.TrimSpace(m.Brief), "\r\n", "\n")
}

// orchestratorIdentity repeats the goal and setup the orchestrator started
// with. One that got its team later has no setup, only its reports.
func orchestratorIdentity(t *store.Team, first string) string {
	first = strings.TrimSpace(strings.ReplaceAll(first, "\r\n", "\n"))
	goal, setup := first, ""
	if i := strings.Index(first, orchestratorIs); i >= 0 {
		goal, setup = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(first[:i]), "---")), first[i:]
	}
	lines := []string{"[Role: orchestrator | your context was cleared]"}
	if goal != "" {
		lines = append(lines, "Your goal (work on it may be under way: look at `tofu team` before you repeat anything):", clip(goal, maxGoal), "")
	}
	if setup != "" {
		lines = append(lines, clip(setup, maxGoal))
	} else {
		lines = append(lines, orchestratorIs+" These roles report to you:")
		for _, m := range t.Reports(store.Orchestrator) {
			l := fmt.Sprintf("- %s: %s", m.Role, m.Kind)
			if n := strings.TrimSpace(m.Note); n != "" {
				l += ". " + n
			}
			lines = append(lines, l)
		}
		lines = append(lines, "Delegate with `tofu team ask <role> \"<task>\"` and `tofu team wait <id>`.")
	}
	return strings.Join(append(lines, taskMarker), "\n")
}

// withIdentity puts an agent's role before a message if it needs it. told says
// whether the message has it now.
func (r *Registry) withIdentity(ctx context.Context, a store.Agent, text string) (out string, told bool) {
	if !a.NeedsBrief || slashCommand.MatchString(text) {
		return text, false
	}
	id := r.identity(ctx, a)
	switch {
	case id == "" || strings.HasPrefix(text, id):
		return text, true
	case len(id)+2+len(text) > maxMessage:
		return text, false // the next message may have room for it
	}
	return id + "\n\n" + text, true
}

// forgetsRole notes that an agent's context is being cleared.
func (r *Registry) forgetsRole(ctx context.Context, a store.Agent) error {
	if a.Role == "" {
		return nil
	}
	return r.d.Store.SetNeedsBrief(ctx, a.ID)
}

// clearACP is /clear for an ACP agent: a new conversation (ADR 0037).
func (r *Registry) clearACP(ctx context.Context, a store.Agent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.acpSessions[a.ID]
	if s == nil {
		return fmt.Errorf("%w: acp session is no longer running", errs.Conflict)
	}
	s.mu.Lock()
	busy, keepsRole := s.turnActive || len(s.pending) > 0, s.systemAppend != ""
	s.mu.Unlock()
	if busy {
		return fmt.Errorf("%w: the agent is busy; wait for it to finish before clearing", errs.Conflict)
	}
	a, err := r.freshACPLocked(ctx, a)
	if err != nil {
		return err
	}
	if !keepsRole { // else it is in its system prompt
		if err := r.forgetsRole(ctx, a); err != nil {
			return err
		}
	}
	r.publish(ctx, EventUpdated, a.SessionID)
	return nil
}

func isClear(a store.Agent, text string) bool {
	return a.Kind != "shell" && strings.TrimSpace(text) == clearCommand
}

func isACP(a store.Agent) bool { return a.Runtime == settings.RuntimeACP }
