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
