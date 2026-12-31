package session

import (
	"context"
	"os"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

// An agent that works but shows no sign of it for long may be stuck (ADR
// 0054). Tofu only says so: it never stops or restarts it by itself.

const (
	quietAfter = 10 * time.Minute
	// A command can take long without a word: a build, a test suite.
	quietCommand = 30 * time.Minute
	// quietGap between two looks means the computer slept: nobody was quiet.
	quietGap = time.Minute
)

// watchQuiet looks for agents that went quiet. Called with mu held, every few
// seconds.
func (r *Registry) watchQuiet(ctx context.Context, live []store.Agent) {
	now := r.d.Now()
	if now.Sub(r.quietLook) > quietGap {
		r.quietFrom = now
	}
	r.quietLook = now
	for _, a := range live {
		since := r.quietSince(a, now)
		old, was := r.quiet.Load(a.ID)
		switch {
		case since == 0 && was:
			r.quiet.Delete(a.ID)
		case since != 0 && (!was || old.(int64) != since):
			r.quiet.Store(a.ID, since)
		default:
			continue
		}
		r.publish(ctx, EventUpdated, a.SessionID)
	}
}

// quietSince is when a working agent last did something, 0 if that was
// recently or it has a reason to be quiet.
func (r *Registry) quietSince(a store.Agent, now time.Time) int64 {
	t := r.tracks[a.ID]
	if a.State != StateWorking || t == nil || len(t.running) > 0 || r.isWaiting(a.ID) {
		return 0
	}
	last := time.Unix(a.UpdatedAt, 0)
	for _, at := range []time.Time{t.last, r.quietFrom} {
		if at.After(last) {
			last = at
		}
	}
	limit := quietAfter
	if _, busy := r.waitingCmd.Load(a.ID); busy {
		limit = quietCommand
	}
	if now.Sub(last) < limit {
		return 0
	}
	// Its log grows with everything it says or does; only now worth a look.
	if a.Transcript != "" {
		if st, err := os.Stat(a.Transcript); err == nil && st.ModTime().After(last) {
			if last = st.ModTime(); now.Sub(last) < limit {
				return 0
			}
		}
	}
	return last.Unix()
}

func (r *Registry) isWaiting(agentID string) bool {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	return len(r.waits[agentID]) > 0
}
