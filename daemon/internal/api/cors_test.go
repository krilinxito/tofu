package api

import (
	"net/http"
	"net/http/httptest"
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
