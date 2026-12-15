package auth

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

// devices is a fake DeviceLookup: token -> device id.
type devices map[string]string

func (d devices) Lookup(token string) (string, bool) {
	id, ok := d[token]
	return id, ok
}

const phoneToken = "p0000000000000000000000000000000000000000000000000000000000000000"

func TestMiddleware(t *testing.T) {
	s, tok := newStore(t)
	g := Gate{File: s, Devices: devices{phoneToken: "phone1"}}
	h := Middleware(g, "owner@example.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		{"owner via tailscale, device token", map[string]string{"Authorization": "Bearer " + phoneToken, "Tailscale-User-Login": "Owner@Example.com"}, 418},
		{"owner via tailscale, this computer's token", map[string]string{"Authorization": "Bearer " + tok, "Tailscale-User-Login": "Owner@Example.com"}, 401},
		{"device token locally", map[string]string{"Authorization": "Bearer " + phoneToken}, 418},
		{"owner via tailscale without token", map[string]string{"Tailscale-User-Login": "owner@example.com"}, 401},
		{"stranger via tailscale", map[string]string{"Authorization": "Bearer " + phoneToken, "Tailscale-User-Login": "eve@example.com"}, 403},
		{"tagged device", map[string]string{"Authorization": "Bearer " + phoneToken, "X-Forwarded-For": "100.64.0.9"}, 403},
		{"funnel", map[string]string{"Authorization": "Bearer " + phoneToken, "Tailscale-Funnel-Request": "?1", "X-Forwarded-For": "203.0.113.5"}, 403},
		{"forwarded", map[string]string{"Authorization": "Bearer " + phoneToken, "Forwarded": "for=203.0.113.5"}, 403},
		{"forwarded host only", map[string]string{"Authorization": "Bearer " + phoneToken, "X-Forwarded-Host": "pc.ts.net"}, 403},
		{"other tailscale header", map[string]string{"Authorization": "Bearer " + phoneToken, "Tailscale-User-Name": "Owner"}, 403},
		{"local page with origin", map[string]string{"Authorization": "Bearer " + tok, "Origin": "http://127.0.0.1:47800"}, 418},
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
	h := Middleware(Gate{File: s}, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Tailscale-User-Login", "anyone@example.com")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

// The table of the security review (DESIGN §12 S3): local or remote, with or
// without the token, owner or not.
func TestRemoteNeedsOwnerIdentity(t *testing.T) {
	s, tok := newStore(t)
	h := Middleware(Gate{File: s, Devices: devices{phoneToken: "phone1"}}, "owner@example.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	local, remoteToken := "Bearer "+tok, "Bearer "+phoneToken
	remote := func(login string) map[string]string {
		m := map[string]string{"X-Forwarded-For": "100.64.0.9", "X-Forwarded-Proto": "https"}
		if login != "" {
			m["Tailscale-User-Login"] = login
		}
		return m
	}
	for _, c := range []struct {
		name  string
		hdr   map[string]string
		token bool
		want  int
	}{
		{"local with token", nil, true, 200},
		{"local without token", nil, false, 401},
		{"remote owner with token", remote("owner@example.com"), true, 200},
		{"remote owner without token", remote("owner@example.com"), false, 401},
		{"remote other user with token", remote("eve@example.com"), true, 403},
		{"remote without identity with token", remote(""), true, 403},
	} {
		r := httptest.NewRequest("GET", "/api/v1/peers", nil)
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if c.token && c.hdr == nil {
			r.Header.Set("Authorization", local)
		} else if c.token {
			r.Header.Set("Authorization", remoteToken)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, w.Code, c.want)
		}
	}
}

func TestProxied(t *testing.T) {
	for _, c := range []struct {
		hdr  string
		want bool
	}{
		{"", false}, {"Origin", false}, {"Authorization", false}, {"X-Tofu-Agent", false},
		{"Forwarded", true}, {"X-Forwarded-For", true}, {"X-Forwarded-Host", true},
		{"Tailscale-User-Login", true}, {"Tailscale-Funnel-Request", true}, {"tailscale-user-name", true},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if c.hdr != "" {
			r.Header[c.hdr] = []string{"x"}
		}
		if got := Proxied(r); got != c.want {
			t.Errorf("%q: got %v", c.hdr, got)
		}
	}
}

// This computer's own token never works from afar, and says so (ADR 0019);
// requests report which device they came from.
func TestGate(t *testing.T) {
	s, tok := newStore(t)
	var got string
	h := Middleware(Gate{File: s, Devices: devices{phoneToken: "phone1"}}, "owner@example.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = DeviceOf(r)
	}))
	owner := map[string]string{"Tailscale-User-Login": "owner@example.com", "X-Forwarded-For": "100.64.0.9"}
	for _, c := range []struct {
		name, token string
		hdr         map[string]string
		want        int
		device      string
	}{
		{"file token here", tok, nil, 200, ""},
		{"device token here", phoneToken, nil, 200, "phone1"},
		{"device token from afar", phoneToken, owner, 200, "phone1"},
		{"file token from afar", tok, owner, 401, ""},
	} {
		got = "unset"
		r := httptest.NewRequest("GET", "/", nil)
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		r.Header.Set("Authorization", "Bearer "+c.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: %d", c.name, w.Code)
		}
		if c.want == 200 && got != c.device {
			t.Errorf("%s: device %q", c.name, got)
		}
		if c.name == "file token from afar" && !strings.Contains(w.Body.String(), "pair_again") {
			t.Errorf("%s: %s", c.name, w.Body)
		}
	}
}
