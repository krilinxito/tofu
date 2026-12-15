package auth

import (
	"encoding/json"
	"net/http"
	"strings"
)

const (
	// WSProtocol is the WebSocket subprotocol the server selects.
	WSProtocol = "tofu"
	// WSTokenPrefix carries the token in Sec-WebSocket-Protocol, because
	// browsers can't set Authorization on WebSocket upgrades (ADR 0003).
	WSTokenPrefix = "tofu.token."

	tailscaleLoginHeader = "Tailscale-User-Login"
)

// Middleware requires the bearer token on every request (S2) and, for
// requests that came through `tailscale serve`, the owner's login (S3).
func Middleware(s *Store, ownerLogin string, next http.Handler) http.Handler {
	return OwnerOnly(ownerLogin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Check(Presented(r)) {
			deny(w, http.StatusUnauthorized, "unauthorized", "missing or invalid token")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// OwnerOnly refuses remote requests that aren't the owner's (S3). A request
// is remote when it came through a proxy (`tailscale serve` connects from
// loopback too). Tagged devices and Funnel arrive without an identity, so a
// remote request without Tailscale-User-Login is refused as well.
func OwnerOnly(ownerLogin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login := r.Header.Get(tailscaleLoginHeader)
		switch {
		case login == "" && !Proxied(r):
			// From this device.
		case login == "":
			deny(w, http.StatusForbidden, "forbidden", "remote request without a tailnet identity")
			return
		case ownerLogin == "" || !strings.EqualFold(login, ownerLogin):
			deny(w, http.StatusForbidden, "forbidden", "tailnet user is not the owner")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Proxied reports whether a request came through a proxy: it carries
// Forwarded, an X-Forwarded-* or a Tailscale-* header. `tailscale serve`
// strips identity headers clients send and adds its own.
func Proxied(r *http.Request) bool {
	if r.Header.Get("Forwarded") != "" {
		return true
	}
	for h := range r.Header {
		h = strings.ToLower(h)
		if strings.HasPrefix(h, "tailscale-") || strings.HasPrefix(h, "x-forwarded-") {
			return true
		}
	}
	return false
}

// Presented returns the token a request carries, "" if none.
func Presented(r *http.Request) string {
	if h := r.Header.Get("Authorization"); h != "" {
		if t, ok := strings.CutPrefix(h, "Bearer "); ok {
			return strings.TrimSpace(t)
		}
		return ""
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return ""
	}
	for _, h := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, p := range strings.Split(h, ",") {
			if t, ok := strings.CutPrefix(strings.TrimSpace(p), WSTokenPrefix); ok {
				return t
			}
		}
	}
	return ""
}

func deny(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
