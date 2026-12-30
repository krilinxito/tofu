// Package usage measures what agents use of the owner's subscriptions
// (DESIGN §18). Tokens come from the agents' own transcripts. The account's
// quota comes from what the agents report; each rise of it is split among
// the agents that were working, by how much they did. That share is an
// estimate: work done outside Tofu at the same time lands on them too.
package usage

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// maxRead bounds one read of a transcript; the rest is read next time.
const maxRead = 8 << 20

// File is how far a transcript has been read.
type File struct {
	Path   string       `json:"path"`
	Offset int64        `json:"offset"`
	LastID string       `json:"last_id,omitempty"` // the call the last counted line belongs to
	Last   agent.Tokens `json:"last"`              // what was counted for it
}

// Read counts the calls added to a transcript since the last read. A call
// written on several lines is counted once, with its newest numbers, so
// what Read returns may take back some of what it returned before.
func (f *File) Read(kind string) ([]agent.Call, error) {
	h, err := os.Open(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // not written yet
	} else if err != nil {
		return nil, err
	}
	defer h.Close()
	st, err := h.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < f.Offset {
		*f = File{Path: f.Path} // replaced: start again
	}
	if st.Size() == f.Offset {
		return nil, nil
	}
	buf := make([]byte, min(st.Size()-f.Offset, maxRead))
	n, err := h.ReadAt(buf, f.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	buf = buf[:n]
	end := bytes.LastIndexByte(buf, '\n')
	if end < 0 {
		if int64(n) == maxRead {
			f.Offset += int64(n) // a line too long to be usage: skip it
		}
		return nil, nil // the last line isn't finished
	}
	var out []agent.Call
	for line := range bytes.SplitSeq(buf[:end], []byte{'\n'}) {
		c, ok := agent.UsageOf(kind, line)
		if !ok {
			continue
		}
		if c.ID != "" && c.ID == f.LastID {
			c.Tokens, f.Last = c.Tokens.Sub(f.Last), c.Tokens
		} else {
			f.LastID, f.Last = c.ID, c.Tokens
		}
		out = append(out, c)
	}
	f.Offset += int64(end) + 1
	return out, nil
}

// Key is who did some work: an agent, or one of its subagents (Owner).
type Key struct{ Agent, Owner string }

// Tracker splits rises of the account quota among the work done since the
// last rise. Safe for concurrent use only under the caller's lock.
type Tracker struct {
	windows map[string]*window // by pool + "/" + window
	credit  map[Key]float64    // work estimated before its tokens are known
}

type window struct {
	used       float64
	resets     int64
	prevResets int64 // reset time of the previous window, so late repeats stay stale
	since      time.Time
	pending    map[Key]float64
	first      time.Time // when the pending work began
}

// restart takes a reading as the base: work counts from here on.
func (w *window) restart(used float64, at time.Time) {
	w.used, w.since, w.pending, w.first = used, at, map[Key]float64{}, time.Time{}
}

// Claude tells its use right after an agent's first answer. When nobody in
// Tofu worked for quietFor before that, most of what such a reading rose is
// from elsewhere (claude.ai, another computer), so at most coldRise points
// count as the agent's (ADR 0048). Antigravity's comes at the end of a turn,
// whose work can be large, so it isn't held to this.
const (
	quietFor  = 5 * time.Minute
	coldStart = time.Minute
	coldRise  = 1.0
)

func (w *window) cold(pool string, at time.Time) bool {
	return pool == "claude" && !w.first.IsZero() && w.first.Sub(w.since) >= quietFor && at.Sub(w.first) <= coldStart
}

// newWindow is how far a reset time may move before it is a new window:
// agy's moves by seconds between reports.
const newWindow = 10 * 60

// resetSkew allows small clock differences when a fresh 0% reading arrives
// without a reset time right as the old window expires.
const resetSkew = 60

func NewTracker() *Tracker { return &Tracker{windows: map[string]*window{}, credit: map[Key]float64{}} }

// Know sets where a window stood, e.g. from before a restart. Work is
// counted only from then on.
func (t *Tracker) Know(q agent.Quota, at time.Time) {
	t.windows[q.Pool+"/"+q.Window] = &window{used: q.Used, resets: q.Resets, since: at, pending: map[Key]float64{}}
}

// Work records that k did work in a pool at a given time.
func (t *Tracker) Work(pool string, k Key, weight float64, at time.Time) {
	weight -= t.credit[k] // that much was already counted
	delete(t.credit, k)
	t.add(pool, k, weight, at)
}

// Estimate records work whose tokens aren't known yet: an ACP agent reports
// them only when its turn ends. The next Work of k counts only the difference.
func (t *Tracker) Estimate(pool string, k Key, weight float64, at time.Time) {
	t.credit[k] += weight
	t.add(pool, k, weight, at)
}

// Settle forgets what was estimated for k: its turn is over, and what it
// reported, if anything, has been counted.
func (t *Tracker) Settle(k Key) { delete(t.credit, k) }

// Used is how much of a window is used, if it was ever reported.
func (t *Tracker) Used(pool, name string, now time.Time) (float64, bool) {
	w := t.windows[pool+"/"+name]
	if w == nil {
		return 0, false
	}
	if w.resets != 0 && now.Unix() >= w.resets {
		return 0, true
	}
	return w.used, true
}

func (t *Tracker) add(pool string, k Key, weight float64, at time.Time) {
	for _, name := range []string{agent.Window5h, agent.WindowWeek} {
		if w := t.windows[pool+"/"+name]; w != nil && !at.Before(w.since) {
			w.pending[k] = max(0, w.pending[k]+weight)
			if weight > 0 && (w.first.IsZero() || at.Before(w.first)) {
				w.first = at
			}
		}
	}
}

// Expire resets any window whose reset time has passed by `now`, returning
// the zeroed readings to record.
func (t *Tracker) Expire(now time.Time) []agent.Quota {
	var out []agent.Quota
	for key, w := range t.windows {
		if w.resets == 0 || now.Unix() < w.resets {
			continue
		}
		pool, win, ok := strings.Cut(key, "/")
		if !ok {
			continue
		}
		w.prevResets = w.resets
		w.resets = 0
		w.restart(0, now)
		out = append(out, agent.Quota{Pool: pool, Window: win, Used: 0, Resets: 0})
	}
	return out
}

// Changed reports whether a reading tells something new: not what is
// known, and not stale.
func (t *Tracker) Changed(q agent.Quota, at time.Time) bool {
	w := t.windows[q.Pool+"/"+q.Window]
	return w == nil || !w.stale(q, at) && (w.used != q.Used || w.resets != q.Resets)
}

// Old reports a reading that says less than what is known: see stale.
func (t *Tracker) Old(q agent.Quota, at time.Time) bool {
	w := t.windows[q.Pool+"/"+q.Window]
	return w != nil && w.stale(q, at)
}

func (w *window) isReset(q agent.Quota, at time.Time) bool {
	if w.resets == 0 {
		return false
	}
	if q.Resets > w.resets+newWindow {
		return true
	}
	// A fresh 0% window (like agy's remaining_fraction=1) omits reset_time once
	// the old window has expired.
	return q.Resets == 0 && q.Used == 0 && at.Unix() >= w.resets-resetSkew
}

// stale reports a reading from an older window or below the known one in the
// same window: use never goes down within a window, so it is an old one, e.g.
// an idle session repeating the last numbers it heard. Taken as the base, it
// would make the next real reading look like a big rise.
func (w *window) stale(q agent.Quota, at time.Time) bool {
	if w.isReset(q, at) {
		return false
	}
	if w.prevResets != 0 && q.Resets != 0 && q.Resets <= w.prevResets+newWindow {
		return true
	}
	return q.Used < w.used
}

// Read applies a reading. It returns the percentage points of the window
// each worker used since the last rise (nothing if the window didn't rise
// or nobody in Tofu was working) and whether a new window started.
func (t *Tracker) Read(q agent.Quota, at time.Time) (map[Key]float64, bool) {
	w := t.windows[q.Pool+"/"+q.Window]
	if w == nil {
		t.Know(q, at)
		return nil, false
	}
	if w.stale(q, at) {
		return nil, false
	}
	reset := w.isReset(q, at)
	rise := q.Used - w.used
	if reset {
		w.prevResets = w.resets
		w.resets = q.Resets
		rise = q.Used // a new window started from nothing
		if rise <= 0 {
			w.restart(q.Used, at)
			return nil, true
		}
	} else if q.Resets != 0 {
		w.resets = q.Resets
	}
	if rise <= 0 {
		w.used = q.Used
		return nil, false
	}
	if w.cold(q.Pool, at) {
		rise = min(rise, coldRise)
	}
	var total float64
	for _, v := range w.pending {
		total += v
	}
	var out map[Key]float64
	if total > 0 {
		out = make(map[Key]float64, len(w.pending))
		for k, v := range w.pending {
			out[k] = rise * v / total
		}
	}
	w.restart(q.Used, at)
	return out, reset
}
