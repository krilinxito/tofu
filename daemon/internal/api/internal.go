package api

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/auth"
)

// Headers `tofu hook` and `tofu statusline` send with a payload.
const (
	HeaderAgent = "X-Tofu-Agent" // TOFU_AGENT_ID
	HeaderTime  = "X-Tofu-Time"  // unix ms when the hook started
)

// maxReport bounds a payload: PostToolUse carries the tool's whole output.
const maxReport = 16 << 20

// loopbackOnly guards /internal (DESIGN §12 S7). These endpoints take no
// token, so they refuse anything that came through a proxy (tailscale serve
// connects from loopback too) or from a web page.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		fromPage := r.Header.Get("Origin") != ""
		if err != nil || ip == nil || !ip.IsLoopback() || fromPage || auth.Proxied(r) {
			writeErr(w, http.StatusForbidden, "forbidden", "only from this device")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// report takes what an agent's hook or statusline was given. It answers
// before doing any work: the agent must never wait for Tofu.
func (s *Server) report(source string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, kind := r.Header.Get(HeaderAgent), r.PathValue("kind")
		if id == "" && source != agent.SourceStatusline {
			writeErr(w, http.StatusBadRequest, "bad_request", "missing "+HeaderAgent)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxReport))
		if err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", err.Error())
			return
		}
		at := time.Now()
		if ms, err := strconv.ParseInt(r.Header.Get(HeaderTime), 10, 64); err == nil && ms > 0 && ms < at.UnixMilli() {
			at = time.UnixMilli(ms)
		}
		b, err := agent.Parse(kind, source, body)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
		http.NewResponseController(w).Flush()
		// Not r.Context(): the hook may be gone already.
		if id == "" {
			err = s.Registry.ObserveOutside(s.Ctx, kind, b)
		} else {
			err = s.Registry.Observe(s.Ctx, id, kind, at, b)
		}
		if err != nil {
			slog.Debug("report", "agent", id, "source", source, "err", err)
		}
	}
}
