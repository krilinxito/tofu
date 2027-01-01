package session

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// A session in which nothing happened is not kept as history (DESIGN §10.0,
// ADR 0021): when it ends and none of its agents had a conversation, it is
// deleted instead. Only Tofu's rows go; the agents' own files are never
// touched, and agents are stopped exactly as before.

// emptyGrace is how long a session that ended by itself (its agents exited,
// or Reconcile no longer found them) is kept before it is forgotten: long
// enough for Reconcile to revive agents the multiplexer failed to list for a
// moment. Sessions the user ends are forgotten at once.
var emptyGrace = time.Minute

// forgetLocked deletes an ended session if none of its agents had a
// conversation, and reports whether it did.
func (r *Registry) forgetLocked(ctx context.Context, id string) (bool, error) {
	delete(r.ended, id)
	x, err := r.d.Store.GetSession(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	} else if err != nil || x.EndedAt == 0 {
		return false, err
	}
	agents, err := r.d.Store.ListAgents(ctx, id)
	if err != nil {
		return false, err
	}
	for _, a := range agents {
		if a.EndedAt == 0 || r.talked(ctx, a) {
			return false, nil
		}
	}
	r.cleanupSessionCheckpoints(ctx, x)
	if err := r.d.Store.DeleteSession(ctx, id); err != nil {
		return false, err
	}
	slog.Info("session ended with nothing in it: not kept", "session", id)
	r.hub.send(Event{Type: EventDeleted, ID: id})
	return true, nil
}

// sweepLocked forgets the sessions that ended by themselves at least
// emptyGrace ago, if nothing happened in them.
func (r *Registry) sweepLocked(ctx context.Context) error {
	now := r.d.Now()
	for id, at := range r.ended {
		if now.Sub(at) < emptyGrace {
			continue
		}
		if _, err := r.forgetLocked(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// ForgetEmpty forgets every ended session in which nothing happened, that
// ended at least emptyGrace ago: those from before this rule, and those whose
// wait was lost when the daemon stopped. It runs with the hourly pruning.
func (r *Registry) ForgetEmpty(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	xs, err := r.d.Store.ListSessions(ctx, "", true)
	if err != nil {
		return 0, err
	}
	cutoff := r.d.Now().Add(-emptyGrace).Unix()
	n := 0
	for _, x := range xs {
		if x.EndedAt == 0 || x.EndedAt > cutoff {
			continue
		}
		gone, err := r.forgetLocked(ctx, x.ID)
		if err != nil {
			return n, err
		}
		if gone {
			n++
		}
	}
	return n, nil
}

// talked reports whether an agent had a conversation: something in its
// transcript, or tokens counted against the subscription. When that can't be
// told for sure, it says yes, so history is never lost by mistake.
func (r *Registry) talked(ctx context.Context, a store.Agent) bool {
	rows, err := r.d.Store.AgentUsage(ctx, a.ID)
	if err != nil {
		return true
	}
	for _, u := range rows {
		if t := u.Tokens; t.Input+t.Output+t.CacheRead+t.CacheWrite > 0 {
			return true
		}
	}
	if a.Conversation == "" || a.Transcript == "" {
		return false // the agent never reported one (a shell never does)
	}
	src, conv, err := r.source(ctx, a, "")
	if err != nil {
		// Claude writes its transcript with the first message: none, none said.
		return !errors.Is(err, errs.NotFound)
	}
	if conv == "" {
		return false
	}
	p, err := transcript.Before(src, -1, 1)
	return err != nil || len(p.Items) > 0
}
