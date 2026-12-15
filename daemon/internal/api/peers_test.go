package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/tailnet"
)

func TestPeers(t *testing.T) {
	e := newEnv(t)
	other := newEnv(t)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("a token left this device")
		}
		w.WriteHeader(401)
	}))
	defer page.Close()
	e.api.Peers = func(context.Context) []tailnet.Peer {
		return []tailnet.Peer{
			{Name: "laptop", URL: other.srv.URL, Online: true},
			{Name: "nas", URL: page.URL, Online: true},
			{Name: "off", URL: other.srv.URL},
		}
	}
	var out struct{ Peers []PeerInfo }
	if c := e.do(t, "GET", "/peers", nil, &out); c != 200 || len(out.Peers) != 3 {
		t.Fatal(c, out)
	}
	if !out.Peers[0].Tofu || out.Peers[1].Tofu || out.Peers[2].Tofu {
		t.Fatalf("%+v", out.Peers)
	}
}

// GET /peers asks other daemons through their `tailscale serve`, without a
// token: the owner must get the 401 that says "Tofu is here" (S3, S16).
func TestRemoteRequestsThroughRouter(t *testing.T) {
	e := newEnv(t)
	serve := map[string]string{"X-Forwarded-For": "100.64.0.9", "X-Forwarded-Proto": "https"}
	owner := map[string]string{"X-Forwarded-For": "100.64.0.9", "Tailscale-User-Login": "me@example.com"}
	with := func(m map[string]string, k, v string) map[string]string {
		c := map[string]string{k: v}
		for a, b := range m {
			c[a] = b
		}
		return c
	}
	bearer := "Bearer " + e.token
	device := "Bearer " + e.pairDevice(t, "phone")
	for _, c := range []struct {
		name string
		hdr  map[string]string
		want int
	}{
		{"local with token", map[string]string{"Authorization": bearer}, 200},
		{"local without token", nil, 401},
		{"remote owner with token", with(owner, "Authorization", device), 200},
		{"remote owner with this computer's token", with(owner, "Authorization", bearer), 401},
		{"remote owner without token", owner, 401},
		{"remote other user with token", with(with(serve, "Tailscale-User-Login", "eve@example.com"), "Authorization", device), 403},
		{"remote without identity with token", with(serve, "Authorization", device), 403},
	} {
		res, _ := e.raw(t, "GET", "/api/v1/sessions", "", c.hdr)
		if res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, res.StatusCode, c.want)
		}
	}
	// What answersAsTofu looks for.
	if res, body := e.raw(t, "GET", "/api/v1/device", "", owner); res.StatusCode != 401 || !strings.Contains(body, `"missing or invalid token"`) {
		t.Fatal("the owner's peer lookup no longer recognizes Tofu:", res.StatusCode, body)
	}
}

func TestStop(t *testing.T) {
	e := newEnv(t)
	stopped := make(chan bool, 1)
	e.api.Stop = func() { stopped <- true }
	h := map[string]string{"Authorization": "Bearer " + e.token}
	if res, _ := e.raw(t, "POST", "/api/v1/stop", "", nil); res.StatusCode != 401 {
		t.Fatal("no token:", res.StatusCode)
	}
	for _, k := range []string{"Tailscale-User-Login", "X-Forwarded-For", "Origin"} {
		h[k] = "http://127.0.0.1:1"
		if res, _ := e.raw(t, "POST", "/api/v1/stop", "", h); res.StatusCode != 403 {
			t.Fatal(k, res.StatusCode)
		}
		delete(h, k)
	}
	if len(stopped) != 0 {
		t.Fatal("stopped from afar")
	}
	if res, _ := e.raw(t, "POST", "/api/v1/stop", "", h); res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("still running")
	}
}
