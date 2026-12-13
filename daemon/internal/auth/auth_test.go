package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	s := NewStore(filepath.Join(t.TempDir(), "sub", "token"))
	tok, err := s.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	return s, tok
}

func TestEnsureIsStable(t *testing.T) {
	s, tok := newStore(t)
	if len(tok) != 64 {
		t.Fatalf("want 64 hex chars, got %d", len(tok))
	}
	again, err := s.Ensure()
	if err != nil || again != tok {
		t.Fatalf("Ensure changed token: %v", err)
	}
}

func TestRotateInvalidatesOld(t *testing.T) {
	s, old := newStore(t)
	// Make sure the mtime differs even on coarse filesystems.
	time.Sleep(20 * time.Millisecond)
	nt, err := s.Rotate()
	if err != nil {
		t.Fatal(err)
	}
	if s.Check(old) || !s.Check(nt) {
		t.Fatal("rotation not applied")
	}
}

func TestReloadsWhenFileChanges(t *testing.T) {
	s, _ := newStore(t)
	other := NewStore(s.Path()) // e.g. `tofu token rotate` in another process
	time.Sleep(20 * time.Millisecond)
	nt, err := other.Rotate()
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	os.Chtimes(s.Path(), future, future)
	if !s.Check(nt) {
		t.Fatal("store did not reload the rotated token")
	}
}

func TestShortTokenRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	os.WriteFile(p, []byte("short"), 0o600)
	if NewStore(p).Check("short") {
		t.Fatal("short token accepted")
	}
}

func TestMiddleware(t *testing.T) {
	s, tok := newStore(t)
	h := Middleware(s, "owner@example.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"no token", nil, 401},
		{"wrong token", map[string]string{"Authorization": "Bearer nope"}, 401},
		{"basic scheme", map[string]string{"Authorization": "Basic " + tok}, 401},
		{"good token", map[string]string{"Authorization": "Bearer " + tok}, 418},
		{"ws subprotocol", map[string]string{"Upgrade": "websocket", "Sec-WebSocket-Protocol": "tofu, tofu.token." + tok}, 418},
		{"subprotocol without upgrade", map[string]string{"Sec-WebSocket-Protocol": "tofu.token." + tok}, 401},
		{"owner via tailscale", map[string]string{"Authorization": "Bearer " + tok, "Tailscale-User-Login": "Owner@Example.com"}, 418},
		{"stranger via tailscale", map[string]string{"Authorization": "Bearer " + tok, "Tailscale-User-Login": "eve@example.com"}, 403},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/api/v1/sessions", nil)
		for k, v := range c.headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, w.Code, c.want)
		}
	}
}

func TestNoOwnerRejectsAllTailnetRequests(t *testing.T) {
	s, tok := newStore(t)
	h := Middleware(s, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Tailscale-User-Login", "anyone@example.com")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}
