// Package power keeps the device awake while agents work (DESIGN §15.3).
package power

import (
	"log/slog"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
)

// Inhibitor stops the device from going to sleep by itself. The screen may
// still turn off. Both calls can be repeated.
type Inhibitor interface {
	Hold() error
	Release() error
}

// Keeper holds the inhibitor while any agent is working or waiting for an
// answer, and a little longer, so the device doesn't doze between turns.
type Keeper struct {
	inh      Inhibitor
	settings func() settings.Settings
	now      func() time.Time

	lastBusy time.Time
	retryAt  time.Time

	mu   sync.Mutex
	held bool
	err  string
}

func NewKeeper(inh Inhibitor, set func() settings.Settings, now func() time.Time) *Keeper {
	if now == nil {
		now = time.Now
	}
	return &Keeper{inh: inh, settings: set, now: now}
}

// Awake reports whether the device is being kept awake, and why it couldn't.
func (k *Keeper) Awake() (bool, string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.held, k.err
}

func (k *Keeper) Look(live []session.View) {
	set, now := k.settings().Power, k.now()
	for _, v := range live {
		for _, a := range v.Agents {
			if a.EndedAt == 0 && (a.State == session.StateWorking || a.State == session.StateNeedsInput) {
				k.lastBusy = now
			}
		}
	}
	grace := time.Duration(set.ReleaseAfter) * time.Minute
	k.want(set.KeepAwake && !k.lastBusy.IsZero() && now.Sub(k.lastBusy) <= grace, now)
}

// Stop lets the device sleep again.
func (k *Keeper) Stop() { k.want(false, k.now()) }

func (k *Keeper) want(hold bool, now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	// Holding is repeated while it lasts: on Linux and macOS the helper
	// program that does it could have died.
	if (!hold && !k.held) || (hold && now.Before(k.retryAt)) {
		return
	}
	f := k.inh.Release
	if hold {
		f = k.inh.Hold
	}
	if err := f(); err != nil {
		slog.Warn("keep awake", "hold", hold, "err", err)
		k.held, k.err, k.retryAt = false, err.Error(), now.Add(time.Minute)
		return
	}
	if hold != k.held {
		slog.Info("keep awake", "on", hold)
	}
	k.held, k.err = hold, ""
}
