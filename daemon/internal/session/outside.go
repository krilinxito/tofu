package session

import (
	"context"
	"os"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/usage"
)

// outsideAgent stands for the work of agents Tofu didn't start (DESIGN §18).
const outsideAgent = "outside"

const (
	maxOutside   = 64      // transcripts followed at once
	outsideStart = 4 << 20 // first read: only the end of a transcript
)

// ObserveOutside takes the statusline of an agent Tofu didn't start, e.g.
// one in the user's own terminal. It moves the account's windows, and its
// work takes its part of a rise, which would otherwise land on Tofu's
// agents. Nothing else of it is kept.
func (r *Registry) ObserveOutside(ctx context.Context, kind string, b agent.Batch) error {
	if len(b.Quota) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.loadQuota(ctx); err != nil {
		return err
	}
	now := r.d.Now()
	if err := r.expireWindows(ctx, now); err != nil {
		return err
	}
	r.outsideWork(kind, b.Transcript, now)
	return r.accountReading(ctx, b.Quota, now)
}

// accountReading applies a reading of the account that didn't come from one
// of Tofu's agents. Called with r.mu held.
func (r *Registry) accountReading(ctx context.Context, quota []agent.Quota, now time.Time) error {
	if err := r.expireWindows(ctx, now); err != nil {
		return err
	}
	rise := false
	for _, q := range quota {
		if q.Resets > 0 && q.Resets < now.Unix()-600 {
			continue
		}
		rise = rise || r.usage.Changed(q, now)
	}
	if !rise {
		return nil
	}
	l := &ledger{rows: map[usage.Key]*store.Usage{}, dirty: map[usage.Key]bool{}}
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return err
	}
	for _, x := range live {
		r.scan(ctx, l, x, now) // a transcript that can't be read counts nothing
	}
	return r.split(ctx, l, quota, now)
}

// outsideWork counts what an outside agent did since its last report: only
// the token numbers of its transcript, which must be in the agents' own
// folders like any transcript Tofu reads (S12).
func (r *Registry) outsideWork(kind, path string, now time.Time) {
	if path == "" || (kind != "claude" && kind != "agy") || r.d.Transcripts.Check(path) != nil {
		return
	}
	f := r.outside[path]
	if f == nil {
		if len(r.outside) >= maxOutside {
			clear(r.outside)
		}
		f = &usage.File{Path: path}
		if st, err := os.Stat(path); err == nil && st.Size() > outsideStart {
			f.Offset = st.Size() - outsideStart // a cut first line is skipped
		}
		r.outside[path] = f
	}
	calls, err := f.Read(kind)
	if err != nil {
		return
	}
	for _, c := range calls {
		at := c.At
		if at.IsZero() || at.After(now) {
			at = now
		}
		r.usage.Work(c.Pool, usage.Key{Agent: outsideAgent}, c.Tokens.Weight(), at)
	}
}
