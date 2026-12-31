package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"sync"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Book keeps the phones that get notifications by push, in the database and
// in memory: the watcher reads it every two seconds.
type Book struct {
	st   *store.Store
	mu   sync.Mutex
	list []Phone
}

func NewBook(ctx context.Context, st *store.Store) (*Book, error) {
	b := &Book{st: st}
	return b, b.load(ctx)
}

func (b *Book) load(ctx context.Context) error {
	ps, err := b.st.Phones(ctx)
	if err != nil {
		return err
	}
	list := make([]Phone, 0, len(ps))
	for _, p := range ps {
		list = append(list, Phone{Endpoint: p.Endpoint, Key: p.Key, Auth: p.Auth, Device: p.Device, Name: p.Name, Paired: p.PairedDevice})
	}
	b.mu.Lock()
	b.list = list
	b.mu.Unlock()
	return nil
}

// List is every phone; the caller must not change it.
func (b *Book) List() []Phone {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.list
}

// PhoneID names a phone without giving away its endpoint, which is a secret.
func PhoneID(endpoint string) string {
	h := sha256.Sum256([]byte("tofu phone " + endpoint))
	return hex.EncodeToString(h[:8])
}

// Add registers a phone, or updates it when it registers again.
func (b *Book) Add(ctx context.Context, p Phone) (string, error) {
	if err := p.Check(); err != nil {
		return "", err
	}
	err := b.st.PutPhone(ctx, store.Phone{Endpoint: p.Endpoint, Key: p.Key, Auth: p.Auth, Device: p.Device, Name: p.Name, PairedDevice: p.Paired})
	if err != nil {
		return "", err
	}
	// A browser that subscribes again gets a new address, and the old one can
	// go on working for a while: it would show everything twice.
	for _, old := range b.List() {
		if p.Paired != "" && old.Paired == p.Paired && old.Endpoint != p.Endpoint {
			if err := b.st.DeletePhone(ctx, old.Endpoint); err != nil {
				return "", err
			}
		}
	}
	return PhoneID(p.Endpoint), b.load(ctx)
}

// Remove forgets a phone by its id; false if there was none.
func (b *Book) Remove(ctx context.Context, id string) (bool, error) {
	for _, p := range b.List() {
		if PhoneID(p.Endpoint) == id {
			if err := b.st.DeletePhone(ctx, p.Endpoint); err != nil {
				return false, err
			}
			return true, b.load(ctx)
		}
	}
	return false, nil
}

// Forget drops a phone whose endpoint is gone.
func (b *Book) Forget(endpoint string) {
	ctx := context.Background()
	if err := b.st.DeletePhone(ctx, endpoint); err != nil {
		slog.Warn("can't forget a phone", "err", err)
		return
	}
	b.load(ctx)
}

// ForgetDevice drops the phones a revoked paired device registered.
func (b *Book) ForgetDevice(ctx context.Context, device string) error {
	if err := b.st.DeletePhonesOf(ctx, device); err != nil {
		return err
	}
	return b.load(ctx)
}
