package session

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Reconcile makes the store match the multiplexer (DESIGN §8.4):
//   - live sessions whose multiplexer session is gone (or whose pane is
//     dead) become ended;
//   - live sessions get their current pane IDs (they change when the
//     multiplexer server restarts);
//   - multiplexer sessions that match a stored session by name are
//     re-linked, reviving it if it had been marked ended;
//   - every other pane is reported as untracked.
//
// If the multiplexer can't be listed, nothing is changed.
func (r *Registry) Reconcile(ctx context.Context) error {
	panes, err := r.d.Mux.ListPanes(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	bySession := map[string]mux.Pane{}
	for _, p := range panes {
		if _, ok := bySession[p.SessionName]; !ok { // first pane = the agent's
			bySession[p.SessionName] = p
		}
	}

	live, err := r.d.Store.ListSessions(ctx, "", false)
	if err != nil {
		return err
	}
	claimed := map[string]bool{}
	for _, x := range live {
		p, ok := bySession[x.MuxSession]
		if ok {
			claimed[x.MuxSession] = true
		}
		switch {
		case !ok || p.Dead:
			r.markEnded(&x)
		case p.PaneID != x.MuxPane:
			x.MuxPane, x.UpdatedAt = p.PaneID, r.d.Now().Unix()
		default:
			continue
		}
		if err := r.d.Store.UpdateSession(ctx, x); err != nil {
			return err
		}
	}

	var untracked []Untracked
	for _, p := range panes {
		if claimed[p.SessionName] || p.Dead {
			continue
		}
		claimed[p.SessionName] = true
		x, err := r.d.Store.FindByMuxSession(ctx, p.SessionName)
		switch {
		case err == nil:
			slog.Info("re-linked session", "id", x.ID, "mux", p.SessionName)
			x.State, x.EndedAt, x.MuxPane, x.UpdatedAt = StateStarting, 0, p.PaneID, r.d.Now().Unix()
			if err := r.d.Store.UpdateSession(ctx, x); err != nil {
				return err
			}
		case errors.Is(err, store.ErrNotFound):
			untracked = append(untracked, Untracked{MuxSession: p.SessionName, Window: p.WindowName, Pane: p.PaneID, Command: p.CurrentCommand})
		default:
			return err
		}
	}
	r.umu.Lock()
	r.untracked = untracked
	r.umu.Unlock()
	return nil
}

// Watch reconciles every interval until ctx is done.
func (r *Registry) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.Reconcile(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("reconcile", "err", err)
			}
		}
	}
}
