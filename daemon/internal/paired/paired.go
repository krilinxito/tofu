// Package paired keeps the devices paired with this daemon (ADR 0019): each
// has its own token, kept only as a hash, so one can be revoked without the
// others. A device gets its token by redeeming a one-time pairing code.
package paired

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	// CodeTTL is how long a pairing code works.
	CodeTTL = 5 * time.Minute
	// After this many wrong codes in failWindow, redeeming waits.
	maxFailures = 10
	failWindow  = time.Minute
	// last_used is written at most this often per device.
	touchEvery = time.Minute
	maxName    = 64
)

var (
	ErrBadCode = errors.New("this pairing code is wrong, used or expired")
	ErrTooMany = errors.New("too many wrong pairing codes; try again in a minute")
)

// Registry is the paired devices, in the database and in memory: every
// request looks its token up here.
type Registry struct {
	st *store.Store
	// Now is the clock; replaced in tests.
	Now func() time.Time
	// OnRevoke runs after a device is revoked, e.g. to forget its phones.
	OnRevoke func(ctx context.Context, id string)

	mu     sync.Mutex
	byHash map[string]*entry
	codes  map[string]time.Time // code hash -> expiry
	fails  []time.Time
}

type entry struct {
	id      string
	touched time.Time
}

func New(ctx context.Context, st *store.Store) (*Registry, error) {
	r := &Registry{st: st, Now: time.Now, byHash: map[string]*entry{}, codes: map[string]time.Time{}}
	ds, err := st.Devices(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		r.byHash[d.TokenHash] = &entry{id: d.ID, touched: time.Unix(d.LastUsed, 0)}
	}
	return r, nil
}

func hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func random(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Lookup returns the device a token belongs to. Tokens are random 256-bit
// values, so looking up their hash leaks nothing useful through timing.
func (r *Registry) Lookup(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	h := hash(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byHash[h]
	if !ok {
		return "", false
	}
	if now := r.Now(); now.Sub(e.touched) >= touchEvery {
		e.touched = now
		id := e.id
		go func() {
			if err := r.st.TouchDevice(context.Background(), id, now); err != nil {
				slog.Debug("device last used", "err", err)
			}
		}()
	}
	return e.id, true
}

// NewCode makes a one-time pairing code. Only its hash is kept, in memory:
// a restart ends every pending code.
func (r *Registry) NewCode() (string, time.Time, error) {
	code, err := random(16)
	if err != nil {
		return "", time.Time{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.prune(now)
	exp := now.Add(CodeTTL)
	r.codes[hash(code)] = exp
	return code, exp, nil
}

// prune drops expired codes and old failures; r.mu is held.
func (r *Registry) prune(now time.Time) {
	for h, exp := range r.codes {
		if !now.Before(exp) {
			delete(r.codes, h)
		}
	}
	keep := r.fails[:0]
	for _, t := range r.fails {
		if now.Sub(t) < failWindow {
			keep = append(keep, t)
		}
	}
	r.fails = keep
}

// Redeem exchanges a pairing code for a new device and its token. A code
// works once: right or wrong, it is gone after this.
func (r *Registry) Redeem(ctx context.Context, code, name string) (string, store.Device, error) {
	r.mu.Lock()
	now := r.Now()
	r.prune(now)
	if len(r.fails) >= maxFailures {
		r.mu.Unlock()
		return "", store.Device{}, ErrTooMany
	}
	h := hash(strings.TrimSpace(strings.ToLower(code)))
	exp, ok := r.codes[h]
	delete(r.codes, h)
	if !ok || !now.Before(exp) {
		r.fails = append(r.fails, now)
		r.mu.Unlock()
		return "", store.Device{}, ErrBadCode
	}
	r.mu.Unlock()

	id, err := random(8)
	if err != nil {
		return "", store.Device{}, err
	}
	token, err := random(32)
	if err != nil {
		return "", store.Device{}, err
	}
	d := store.Device{ID: id, Name: CleanName(name), TokenHash: hash(token), Created: now.Unix(), LastUsed: now.Unix()}
	if err := r.st.AddDevice(ctx, d); err != nil {
		return "", store.Device{}, err
	}
	r.mu.Lock()
	r.byHash[d.TokenHash] = &entry{id: d.ID, touched: now}
	r.mu.Unlock()
	return token, d, nil
}

// CleanName makes a device name safe to keep and show.
func CleanName(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f {
			return ' '
		}
		return c
	}, name)), " ")
	for utf8.RuneCountInString(name) > maxName {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	if name == "" {
		return "device"
	}
	return name
}

func (r *Registry) List(ctx context.Context) ([]store.Device, error) {
	ds, err := r.st.Devices(ctx)
	if ds == nil {
		ds = []store.Device{}
	}
	return ds, err
}

// Rename returns store.ErrNotFound if there is no such device.
func (r *Registry) Rename(ctx context.Context, id, name string) error {
	return r.st.RenameDevice(ctx, id, CleanName(name))
}

// Revoke forgets a device: its token stops working at once. Its open
// connections notice within seconds (api.revocable). Returns
// store.ErrNotFound if there is no such device.
func (r *Registry) Revoke(ctx context.Context, id string) error {
	if err := r.st.DeleteDevice(ctx, id); err != nil {
		return err
	}
	r.mu.Lock()
	for h, e := range r.byHash {
		if e.id == id {
			delete(r.byHash, h)
		}
	}
	r.mu.Unlock()
	if r.OnRevoke != nil {
		r.OnRevoke(ctx, id)
	}
	return nil
}
