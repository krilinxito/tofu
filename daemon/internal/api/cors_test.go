package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOriginPolicy(t *testing.T) {
	o := OriginPolicy{Extra: []string{"https://tofu.example.com"}}
	for _, ok := range []string{
		"https://pc.tail0000.ts.net", "https://laptop.tail0000.ts.net", "http://127.0.0.1:47800",
		"http://localhost:5173", "https://tofu.example.com", "http://tauri.localhost",
	} {
		if !o.Allowed(ok) {
			t.Errorf("%s should be allowed", ok)
		}
	}
	for _, bad := range []string{
		"", "null", "http://pc.tail0000.ts.net", "https://evil.example", "https://ts.net.evil.example",
		"https://evilts.net", "http://192.168.1.5:47800", "https://localhost", "file://", "http://tauri.localhost.evil.io", "http://x.tauri.localhost", "https://tofu.example.com.evil.io",
	} {
		if o.Allowed(bad) {
			t.Errorf("%s should be refused", bad)
		}
	}
}

func TestCORSMiddleware(t *testing.T) {
	o := OriginPolicy{}
	h := o.cors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) }))

	do := func(method, origin string, preflight bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/sessions", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if preflight {
			r.Header.Set("Access-Control-Request-Method", "POST")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := do("OPTIONS", "https://laptop.tail0000.ts.net", true)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://laptop.tail0000.ts.net" ||
		w.Header().Get("Access-Control-Allow-Headers") == "" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("allowed preflight: %d %v", w.Code, w.Header())
	}
	if w := do("OPTIONS", "https://evil.example", true); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("refused preflight: %d %v", w.Code, w.Header())
	}
	if w := do("GET", "https://laptop.tail0000.ts.net", false); w.Code != 418 || w.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Fatalf("allowed request: %d", w.Code)
	}
	// A disallowed origin still reaches auth (which needs the token) but
	// gets no CORS headers, so the browser hides the response.
	if w := do("GET", "https://evil.example", false); w.Code != 418 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("refused request: %d %v", w.Code, w.Header())
	}
	if w := do("GET", "", false); w.Code != 418 || w.Header().Get("Vary") != "" {
		t.Fatalf("same-origin/no-origin: %d %v", w.Code, w.Header())
	}
}

func TestCSP(t *testing.T) {
	o := OriginPolicy{Extra: []string{"https://x.example/", "http://box:8080", "https://evil.example; script-src *", "javascript:alert(1)", "https://u@h.example"}}
	csp := o.CSP()
	for _, want := range []string{
		"frame-ancestors 'none'", "default-src 'self'", "object-src 'none'", "base-uri 'none'",
		"https://*.ts.net", "wss://*.ts.net", "ws://127.0.0.1:*",
		"https://x.example wss://x.example", "http://box:8080 ws://box:8080",
	} {
		if !strings.Contains(csp, want) {
			t.Errorf("missing %q in %s", want, csp)
		}
	}
	for _, bad := range []string{"evil", "javascript", "h.example", "script-src *", "tauri", "ipc:"} {
		if strings.Contains(csp, bad) {
			t.Errorf("%q leaked into %s", bad, csp)
		}
	}
	if strings.Count(csp, "script-src") != 1 {
		t.Error("a directive was injected:", csp)
	}
}

// The page gets the CSP; files and API answers keep theirs.
func TestUICSP(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/", "/index.html", "/nope"} {
		res, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if c := res.Header.Get("Content-Security-Policy"); !strings.Contains(c, "frame-ancestors 'none'") {
			t.Errorf("%s: %q", p, c)
		}
	}
	res, err := http.Get(e.srv.URL + "/api/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if c := res.Header.Get("Content-Security-Policy"); strings.Contains(c, "frame-ancestors") {
		t.Error("the API got the page's CSP:", c)
	}
}
