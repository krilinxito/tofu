package session

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Reconcile makes the store match the multiplexer (DESIGN §8.4):
//   - live agents whose multiplexer session is gone (or whose pane is dead)
//     become ended, and so does their session once all its agents have;
//   - live agents get their current pane IDs;
//   - multiplexer sessions that match a stored agent by name are re-linked,
//     reviving the agent (and its session) if it had been marked ended;
//   - every other pane is reported as untracked.
//
// If the multiplexer can't be listed, nothing is changed.
func (r *Registry) Reconcile(ctx context.Context) error {
	listed := time.Now()
	panes, err := r.d.Mux.ListPanes(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadHandoffs(ctx)

	byMux := map[string]mux.Pane{}
	for _, p := range panes {
		if _, ok := byMux[p.SessionName]; !ok { // first pane = the agent's
			byMux[p.SessionName] = p
		}
	}

	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return err
	}
	claimed := map[string]bool{}
	touched := map[string]bool{}
	var alive, lost []store.Agent
	for _, a := range live {
		if a.Runtime == settings.RuntimeACP {
			if r.acpClosing.Load() {
				continue
			}
			s := r.acpSessions[a.ID]
			if s == nil || !s.driver.Alive() {
				// Its process is gone. If it went with the daemon that ran it,
				// the agent is resumed below (ADR 0044).
				before := a
				if err := r.endAgent(ctx, &a); err != nil {
					return err
				}
				if s == nil {
					lost = append(lost, before)
				}
				touched[a.SessionID] = true
				continue
			}
			alive = append(alive, a)
			continue
		}
		p, ok := byMux[a.MuxSession]
		if ok {
			claimed[a.MuxSession] = true
			delete(r.born, a.ID)
		}
		switch {
		case !ok && r.born[a.ID].After(listed):
			// Started while the panes were being listed: the next list has it.
		case !ok || p.Dead:
			wasActive := a.State == StateWorking || a.State == StateNeedsInput || a.State == StateError || r.hasOpenHandoffLocked(a.ID)
			prevAgent := a
			delete(r.born, a.ID)
			if a.State == StateWorking {
				r.crashed[a.ID] = true
			}
			if err := r.endAgent(ctx, &a); err != nil {
				return err
			}
			if wasActive {
				r.maybeAutoRelayLocked(ctx, prevAgent, "error", "agent process exited unexpectedly")
			}
			touched[a.SessionID] = true
			continue
		case p.PaneID != a.MuxPane:
			a.MuxPane, a.UpdatedAt = p.PaneID, r.d.Now().Unix()
			if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
				return err
			}
		}
		alive = append(alive, a)
	}
	if err := r.settleLocked(ctx, alive); err != nil {
		return err
	}
	r.watchQuiet(ctx, alive)
	if err := r.expireWindows(ctx, r.d.Now()); err != nil {
		slog.Warn("expire usage windows", "err", err)
	}

	var untracked []Untracked
	for _, p := range panes {
		if claimed[p.SessionName] || p.Dead {
			continue
		}
		claimed[p.SessionName] = true
		a, err := r.d.Store.FindAgentByMux(ctx, p.SessionName)
		switch {
		case err == nil:
			slog.Info("re-linked agent", "agent", a.ID, "session", a.SessionID, "mux", p.SessionName)
			a.State, a.EndedAt, a.MuxPane, a.UpdatedAt = StateStarting, 0, p.PaneID, r.d.Now().Unix()
			if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
				return err
			}
			touched[a.SessionID] = true
		case errors.Is(err, store.ErrNotFound):
			untracked = append(untracked, Untracked{MuxSession: p.SessionName, Window: p.WindowName, Pane: p.PaneID, Command: p.CurrentCommand})
		default:
			return err
		}
	}
	for id := range touched {
		if err := r.syncSessionLocked(ctx, id); err != nil {
			return err
		}
		r.publish(ctx, EventUpdated, id)
	}
	r.umu.Lock()
	r.untracked = untracked
	r.umu.Unlock()
	if len(lost) > 0 {
		go r.resumeLost(ctx, lost)
	}
	return r.sweepLocked(ctx)
}

func (r *Registry) Untracked() []Untracked {
	r.umu.Lock()
	defer r.umu.Unlock()
	return append([]Untracked{}, r.untracked...)
}

// Watch reconciles every interval and prunes history hourly until ctx is done.
// Session history and attachment retention windows are read dynamically from
// settings so changes apply without restarting the daemon (ADR 0039).
func (r *Registry) Watch(ctx context.Context, every time.Duration, sessionsRetention, attachmentsRetention func() int) {
	t := time.NewTicker(every)
	defer t.Stop()
	lastPrune := time.Time{}
	for {
		if time.Since(lastPrune) > time.Hour {
			lastPrune = time.Now()
			sessDays := 180
			if sessionsRetention != nil {
				sessDays = sessionsRetention()
			}
			attDays := 30
			if attachmentsRetention != nil {
				attDays = attachmentsRetention()
			}
			evDays := eventDays
			if sessDays == 0 || sessDays > evDays {
				evDays = max(eventDays, 180)
				if sessDays > evDays {
					evDays = sessDays
				}
			}
			if err := r.d.Store.PruneEvents(ctx, lastPrune.AddDate(0, 0, -evDays).Unix()); err != nil {
				slog.Warn("prune events", "err", err)
			}
			if err := r.d.Store.PruneQuota(ctx, lastPrune.AddDate(0, 0, -evDays).Unix()); err != nil {
				slog.Warn("prune quota readings", "err", err)
			}
			if n, err := r.ForgetEmpty(ctx); err != nil {
				slog.Warn("forget empty sessions", "err", err)
			} else if n > 0 {
				slog.Info("forgot ended sessions where nothing happened", "count", n)
			}
			if n, err := r.Prune(ctx, sessDays); err != nil {
				slog.Warn("prune", "err", err)
			} else if n > 0 {
				slog.Info("pruned ended sessions", "count", n, "retention_days", sessDays)
			}
			if n := r.PruneAttachments(ctx, attDays); n > 0 {
				slog.Info("pruned old attachments", "count", n, "retention_days", attDays)
			}
		}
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
