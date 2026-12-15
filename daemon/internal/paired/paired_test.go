package paired

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

func newRegistry(t *testing.T) (*Registry, *store.Store, string, *time.Time) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tofu.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r, err := New(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	r.Now = func() time.Time { return now }
	return r, st, path, &now
}

func pair(t *testing.T, r *Registry, name string) (string, store.Device) {
	t.Helper()
	code, _, err := r.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	tok, d, err := r.Redeem(context.Background(), code, name)
	if err != nil {
		t.Fatal(err)
	}
	return tok, d
}

func TestRedeemOnce(t *testing.T) {
	r, _, _, _ := newRegistry(t)
	ctx := context.Background()
	code, exp, err := r.NewCode()
	if err != nil || len(code) != 32 || exp.Sub(r.Now()) != CodeTTL {
		t.Fatal(code, exp, err)
	}
	tok, d, err := r.Redeem(ctx, code, "Pixel")
	if err != nil || len(tok) != 64 || d.Name != "Pixel" {
		t.Fatal(tok, d, err)
	}
	if id, ok := r.Lookup(tok); !ok || id != d.ID {
		t.Fatal("token doesn't work")
	}
	if _, _, err := r.Redeem(ctx, code, "again"); !errors.Is(err, ErrBadCode) {
		t.Fatal("a used code worked:", err)
	}
}

func TestExpiredCode(t *testing.T) {
	r, _, _, now := newRegistry(t)
	code, _, _ := r.NewCode()
	*now = now.Add(CodeTTL)
	if _, _, err := r.Redeem(context.Background(), code, "late"); !errors.Is(err, ErrBadCode) {
		t.Fatal("an expired code worked:", err)
	}
}

func TestWrongCodesAreLimited(t *testing.T) {
	r, _, _, now := newRegistry(t)
	ctx := context.Background()
	good, _, _ := r.NewCode()
	for i := 0; i < maxFailures; i++ {
		if _, _, err := r.Redeem(ctx, strings.Repeat("0", 32), "x"); !errors.Is(err, ErrBadCode) {
			t.Fatal(err)
		}
	}
	// Even the right code waits now, and isn't used up by trying.
	if _, _, err := r.Redeem(ctx, good, "x"); !errors.Is(err, ErrTooMany) {
		t.Fatal(err)
	}
	*now = now.Add(failWindow)
	if _, _, err := r.Redeem(ctx, good, "x"); err != nil {
		t.Fatal("after a minute:", err)
	}
}

func TestRevokeOnlyThatDevice(t *testing.T) {
	r, _, _, _ := newRegistry(t)
	ctx := context.Background()
	a, da := pair(t, r, "a")
	b, _ := pair(t, r, "b")
	var revoked []string
	r.OnRevoke = func(_ context.Context, id string) { revoked = append(revoked, id) }
	if err := r.Revoke(ctx, da.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Lookup(a); ok {
		t.Fatal("revoked token still works")
	}
	if _, ok := r.Lookup(b); !ok {
		t.Fatal("the other device was cut off")
	}
	if len(revoked) != 1 || revoked[0] != da.ID {
		t.Fatal(revoked)
	}
	if err := r.Revoke(ctx, da.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	ds, _ := r.List(ctx)
	if len(ds) != 1 || ds[0].Name != "b" {
		t.Fatalf("%+v", ds)
	}
}

// Tokens survive a restart, and the database never holds one.
func TestOnlyHashesAreStored(t *testing.T) {
	r, st, path, _ := newRegistry(t)
	tok, d := pair(t, r, "phone")
	again, err := New(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := again.Lookup(tok); !ok || id != d.ID {
		t.Fatal("lost after a restart")
	}
	st.Close()
	for _, f := range []string{path, path + "-wal"} {
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), tok) {
			t.Fatalf("%s holds the token", filepath.Base(f))
		}
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "device",
		"  Redmi\tNote\n8 ":      "Redmi Note 8",
		"a\x00b":                 "a b",
		strings.Repeat("é", 100): strings.Repeat("é", maxName),
	} {
		if got := CleanName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
