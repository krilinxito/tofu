package api

import (
	"context"
	"net/http"
	"net/http/httptest"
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
