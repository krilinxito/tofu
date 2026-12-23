package api

import (
	"net/http"
	"net/url"
	"strings"
)

// AppOrigin is the desktop app's on Windows. Names under localhost never
// leave the machine, so no website can have it.
const AppOrigin = "http://tauri.localhost"

// OriginPolicy decides which browser origins may call the API (§12 S10).
type OriginPolicy struct {
	Extra []string // config.cors_origins, full origins like "https://x.example"
}

// Allowed reports whether a cross-origin page may call this daemon.
func (o OriginPolicy) Allowed(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.Path != "" && u.Path != "/" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case u.Scheme == "https" && strings.HasSuffix(host, ".ts.net"):
		return true
	case u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost"):
		return true
	case origin == AppOrigin:
		return true
	}
	for _, e := range o.Extra {
		if strings.EqualFold(strings.TrimSuffix(e, "/"), origin) {
			return true
		}
	}
	return false
}

// WSPatterns are host patterns for websocket.AcceptOptions.OriginPatterns.
func (o OriginPolicy) WSPatterns() []string {
	ps := []string{"*.ts.net", "127.0.0.1:*", "localhost:*", "127.0.0.1", "localhost", "tauri.localhost"}
	for _, e := range o.Extra {
		if u, err := url.Parse(e); err == nil && u.Host != "" {
			ps = append(ps, u.Host)
		}
	}
	return ps
}

// CSP is the Content-Security-Policy of the web app the daemon serves
// (§12 S9). It is the desktop app's (tauri.conf.json) without Tauri's own
// sources, plus frame-ancestors: the page may talk to this device's loopback,
// other daemons on the tailnet and config.cors_origins, and nothing may frame it.
func (o OriginPolicy) CSP() string {
	connect := []string{"'self'", "blob:", "http://127.0.0.1:*", "ws://127.0.0.1:*", "http://localhost:*", "ws://localhost:*",
		"https://*.ts.net", "wss://*.ts.net"}
	// Players play file links (S15), which may be on another daemon.
	media := []string{"'self'", "blob:", "http://127.0.0.1:*", "http://localhost:*", "https://*.ts.net"}
	// Design Canvas iframes load local/tailnet daemon preview proxies (ADR 0032).
	frame := []string{"'self'", "http://127.0.0.1:*", "http://localhost:*", "https://*.ts.net"}
	for _, e := range o.Extra {
		origin, ws, ok := cspOrigin(e)
		if ok {
			connect = append(connect, origin, ws)
			media = append(media, origin)
			frame = append(frame, origin)
		}
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self' 'wasm-unsafe-eval'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' blob: data:",
		"font-src 'self' data:",
		"media-src " + strings.Join(media, " "),
		"worker-src 'self' blob:",
		"connect-src " + strings.Join(connect, " "),
		"object-src 'none'",
		"frame-src " + strings.Join(frame, " "),
		"base-uri 'none'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

// PreviewFrameAncestors is the CSP frame-ancestors policy applied to Design Canvas
// preview proxy responses so only Tofu itself may frame them (ADR 0032).
func (o OriginPolicy) PreviewFrameAncestors() string {
	anc := []string{"'self'", "http://127.0.0.1:*", "http://localhost:*", AppOrigin, "https://*.ts.net"}
	for _, e := range o.Extra {
		if origin, _, ok := cspOrigin(e); ok {
			anc = append(anc, origin)
		}
	}
	return "frame-ancestors " + strings.Join(anc, " ")
}

// cspOrigin turns a configured origin into CSP sources for it and its
// WebSockets. Anything that isn't a plain http(s) origin is left out, so a
// bad config can't add directives.
func cspOrigin(e string) (origin, ws string, ok bool) {
	u, err := url.Parse(strings.TrimSuffix(e, "/"))
	if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", "", false
	}
	if strings.ContainsAny(u.Host, " ;,'\"\t\r\n") {
		return "", "", false
	}
	switch u.Scheme {
	case "https":
		return "https://" + u.Host, "wss://" + u.Host, true
	case "http":
		return "http://" + u.Host, "ws://" + u.Host, true
	}
	return "", "", false
}

// cors answers preflights and adds CORS headers for allowed origins. It runs
// before auth: preflights carry no token. No cookies are used, so
// Access-Control-Allow-Credentials is never sent.
func (o OriginPolicy) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Add("Vary", "Origin")
		ok := o.Allowed(origin)
		if ok {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Expose-Headers", "Content-Range, Content-Length, Accept-Ranges, Last-Modified, ETag")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			if !ok {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range, If-Match")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
