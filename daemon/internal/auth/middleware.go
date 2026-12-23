package auth

import (
	"context"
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

// DeviceLookup finds the paired device a token belongs to (ADR 0019).
type DeviceLookup interface {
	Lookup(token string) (device string, ok bool)
}

// Gate decides which tokens work: a paired device's from anywhere, and this
// computer's own (the token file, for the CLI and the desktop app) only from
// this computer (ADR 0019).
type Gate struct {
	File    *Store
	Devices DeviceLookup // nil = none
}

// Check returns the paired device a token belongs to ("" for the token
// file) and whether it works for a request that is remote or not.
func (g Gate) Check(token string, remote bool) (device string, ok bool) {
	if g.Devices != nil {
		if id, ok := g.Devices.Lookup(token); ok {
			return id, true
		}
	}
	return "", !remote && g.File.Check(token)
}

type deviceKey struct{}

// DeviceOf is the paired device a request came from; "" with the token
// file, from this computer.
func DeviceOf(r *http.Request) string {
	id, _ := r.Context().Value(deviceKey{}).(string)
	return id
}

// Middleware requires a working token on every request (S2) and, for
// requests that came through `tailscale serve`, the owner's login (S3).
func Middleware(g Gate, ownerLogin string, next http.Handler) http.Handler {
	return MiddlewareFunc(g, func() string { return ownerLogin }, next)
}

// MiddlewareFunc is like Middleware, reading the owner login dynamically so a
// daemon started before Tailscale finishes connecting can accept remote
// requests once Tailscale is up.
func MiddlewareFunc(g Gate, ownerFn func() string, next http.Handler) http.Handler {
	return OwnerOnlyFunc(ownerFn, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := Presented(r)
		remote := Proxied(r)
		id, ok := g.Check(tok, remote)
		switch {
		case ok:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, id)))
		case remote && g.File.Check(tok):
			// A device paired before ADR 0019 holds this computer's own token.
			deny(w, http.StatusUnauthorized, "pair_again", "this device must be paired again")
		default:
			deny(w, http.StatusUnauthorized, "unauthorized", "missing or invalid token")
		}
	}))
}

// OwnerOnly refuses remote requests that aren't the owner's (S3). A request
// is remote when it came through a proxy (`tailscale serve` connects from
// loopback too). Tagged devices and Funnel arrive without an identity, so a
// remote request without Tailscale-User-Login is refused as well.
func OwnerOnly(ownerLogin string, next http.Handler) http.Handler {
	return OwnerOnlyFunc(func() string { return ownerLogin }, next)
}

// OwnerOnlyFunc is like OwnerOnly, resolving the owner login dynamically.
func OwnerOnlyFunc(ownerFn func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ownerLogin := ""
		if ownerFn != nil {
			ownerLogin = ownerFn()
		}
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
