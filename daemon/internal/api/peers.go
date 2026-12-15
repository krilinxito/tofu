package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/tailnet"
)

// PeerInfo is another of the owner's machines (DESIGN §13.3).
type PeerInfo struct {
	tailnet.Peer
	Tofu bool `json:"tofu"` // a daemon answers there
}

// peers lists the owner's other machines on the tailnet and says which of
// them run Tofu. Pairing still needs that machine's token.
func (s *Server) peers(w http.ResponseWriter, r *http.Request) {
	out := []PeerInfo{}
	if s.Peers != nil {
		for _, p := range s.Peers(r.Context()) {
			out = append(out, PeerInfo{Peer: p})
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range out {
		if out[i].Online {
			wg.Go(func() { out[i].Tofu = answersAsTofu(ctx, out[i].URL) })
		}
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, map[string]any{"peers": out})
}

var prober = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// answersAsTofu asks without a token, so a daemon there refuses in its own
// words. Nothing about this device is sent.
func answersAsTofu(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, "GET", url+"/api/v1/device", nil)
	if err != nil {
		return false
	}
	res, err := prober.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var e struct {
		Error struct{ Code, Message string }
	}
	json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
	return res.StatusCode == http.StatusUnauthorized && e.Error.Code == "unauthorized" && e.Error.Message == "missing or invalid token"
}

// stop ends the daemon, for `tofu stop` and the desktop app's installer.
// Agents keep running in the multiplexer. Only this device can ask for it:
// from afar there would be no way to start it again.
func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if s.Stop == nil {
		writeErr(w, http.StatusNotImplemented, "not_supported", "this daemon can't be stopped this way")
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go s.Stop()
}
