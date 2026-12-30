package session

import (
	"context"
	"log/slog"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

const cutTurnNote = "Tofu restarted and this turn was cut short. Send a message to go on."

// resumeLost resumes the ACP agents that ran when the last daemon stopped:
// their processes are its children, so they went with it (ADR 0044). It sends
// them nothing. One that can't be resumed stays ended, with its Resume button.
func (r *Registry) resumeLost(ctx context.Context, lost []store.Agent) {
	started := map[string]bool{}
	for _, a := range lost {
		if ctx.Err() != nil || r.acpClosing.Load() {
			return
		}
		up, tried := started[a.Kind]
		if !tried {
			// Starting a process can take seconds: do it without holding r.mu.
			_, err := r.ensureACPDriver(ctx, a.Kind)
			if err != nil {
				slog.Warn("agents not resumed after the restart", "kind", a.Kind, "err", err)
			}
			up = err == nil
			started[a.Kind] = up
		}
		if !up {
			continue
		}
		if _, err := r.Resume(ctx, a.SessionID, a.ID); err != nil {
			slog.Warn("agent not resumed after the restart", "agent", a.ID, "kind", a.Kind, "err", err)
			continue
		}
		slog.Info("resumed agent after the restart", "agent", a.ID, "kind", a.Kind)
		if a.State == StateWorking || a.State == StateNeedsInput {
			r.noteCutTurn(ctx, a.ID)
		}
	}
}

// noteCutTurn tells the user, in the conversation and with the attention
// mark, that the agent's turn didn't finish.
func (r *Registry) noteCutTurn(ctx context.Context, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.acpSessions[id]; s != nil {
		_ = s.tw.WriteNote(cutTurnNote, true)
	}
	a, err := r.d.Store.GetAgent(ctx, id)
	if err != nil || a.EndedAt != 0 {
		return
	}
	a.Attention = true
	if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
		slog.Warn("mark a cut turn", "agent", id, "err", err)
	}
	r.publish(ctx, EventUpdated, a.SessionID)
}
