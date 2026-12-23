package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPreviewPortProxyAndRewriting(t *testing.T) {
	e := newEnv(t)

	// Local upstream dev server mimicking Vite/Next.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
			io.WriteString(w, `<!doctype html><html><head><link rel="stylesheet" href="/app.css"></head><body><h1>Hello</h1><script type="module" src="/src/main.ts"></script><script type="module">import boot from "/src/boot.js";</script><a href="//cdn.example/x">ext</a></body></html>`)
		case "/app.css":
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, `@import "/base.css"; body { background: url("/bg.png"); color: url('/dot.svg'); mask: url(/m.png); }`)
		case "/src/main.ts":
			w.Header().Set("Content-Type", "application/javascript")
			io.WriteString(w, `import App from "/src/App.svelte"; import '/src/app.css'; const x = () => import("/lazy.js");`)
		case "/redir":
			w.Header().Set("Location", "/dashboard?tab=1")
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)

	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)

	// Create preview session.
	reqBody, _ := json.Marshal(map[string]any{"mode": "port", "port": port, "path": "/"})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/preview/sessions", bytes.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+e.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("create session: %d %s", res.StatusCode, b)
	}
	var sess struct {
		ID    string `json:"id"`
		Nonce string `json:"nonce"`
		Base  string `json:"base"`
		URL   string `json:"url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&sess); err != nil {
		t.Fatal(err)
	}
	if sess.ID == "" || sess.Nonce == "" || !strings.HasPrefix(sess.Base, previewFramePath) {
		t.Fatalf("unexpected session payload: %+v", sess)
	}

	// 1. HTML response rewritten + inspector & shim injected + framing headers fixed.
	htmlRes, err := http.Get(e.srv.URL + sess.URL)
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(htmlRes.Body)
	htmlRes.Body.Close()
	html := string(htmlBytes)
	if htmlRes.StatusCode != 200 {
		t.Fatalf("GET html: %d", htmlRes.StatusCode)
	}
	if xfo := htmlRes.Header.Get("X-Frame-Options"); xfo != "" {
		t.Errorf("X-Frame-Options should be stripped, got %q", xfo)
	}
	if csp := htmlRes.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Errorf("expected preview frame-ancestors CSP, got %q", csp)
	}
	if acao := htmlRes.Header.Get("Access-Control-Allow-Origin"); acao != "*" {
		t.Errorf("expected ACAO *, got %q", acao)
	}
	for _, want := range []string{
		`href="` + sess.Base + `/app.css"`,
		`src="` + sess.Base + `/src/main.ts"`,
		`from "` + sess.Base + `/src/boot.js"`,
		`href="//cdn.example/x"`, // protocol-relative external URL must NOT be rewritten
		`window.__TOFU_PREVIEW__=`,
		sess.Nonce,
		`__TOFU_INSPECTOR_LOADED__`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %q", want)
		}
	}

	// 2. CSS rewriting.
	cssRes, err := http.Get(e.srv.URL + sess.Base + "/app.css")
	if err != nil {
		t.Fatal(err)
	}
	cssBytes, _ := io.ReadAll(cssRes.Body)
	cssRes.Body.Close()
	css := string(cssBytes)
	for _, want := range []string{
		`@import "` + sess.Base + `/base.css"`,
		`url("` + sess.Base + `/bg.png")`,
		`url('` + sess.Base + `/dot.svg')`,
		`url(` + sess.Base + `/m.png)`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("CSS missing %q in %s", want, css)
		}
	}

	// 3. JS module import rewriting.
	jsRes, err := http.Get(e.srv.URL + sess.Base + "/src/main.ts")
	if err != nil {
		t.Fatal(err)
	}
	jsBytes, _ := io.ReadAll(jsRes.Body)
	jsRes.Body.Close()
	js := string(jsBytes)
	for _, want := range []string{
		`from "` + sess.Base + `/src/App.svelte"`,
		`import '` + sess.Base + `/src/app.css'`,
		`import("` + sess.Base + `/lazy.js")`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("JS missing %q in %s", want, js)
		}
	}

	// 4. Redirect Location stays inside preview prefix.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redirRes, err := noFollow.Get(e.srv.URL + sess.Base + "/redir")
	if err != nil {
		t.Fatal(err)
	}
	redirRes.Body.Close()
	if got := redirRes.Header.Get("Location"); got != sess.Base+"/dashboard?tab=1" {
		t.Errorf("redirect Location = %q, want %q", got, sess.Base+"/dashboard?tab=1")
	}

	// 5. Preflight OPTIONS works for opaque sandbox origin.
	optReq, _ := http.NewRequest("OPTIONS", e.srv.URL+sess.Base+"/api/ping", nil)
	optReq.Header.Set("Origin", "null")
	optReq.Header.Set("Access-Control-Request-Method", "POST")
	optRes, err := http.DefaultClient.Do(optReq)
	if err != nil {
		t.Fatal(err)
	}
	optRes.Body.Close()
	if optRes.StatusCode != http.StatusNoContent || optRes.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("OPTIONS preflight: %d %v", optRes.StatusCode, optRes.Header)
	}

	// 6. Self-loop hop header refused.
	hopReq, _ := http.NewRequest("GET", e.srv.URL+sess.URL, nil)
	hopReq.Header.Set(previewHopHeader, "1")
	hopRes, err := http.DefaultClient.Do(hopReq)
	if err != nil {
		t.Fatal(err)
	}
	hopRes.Body.Close()
	if hopRes.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 on preview hop loop, got %d", hopRes.StatusCode)
	}

	// 7b. Bare /api/v1/p/{id} (without trailing slash) redirects cleanly instead of 401.
	bareRes, err := noFollow.Get(e.srv.URL + sess.Base)
	if err != nil {
		t.Fatal(err)
	}
	bareRes.Body.Close()
	if bareRes.StatusCode != http.StatusTemporaryRedirect || bareRes.Header.Get("Location") != sess.Base+"/" {
		t.Errorf("bare preview redirect: %d loc=%q", bareRes.StatusCode, bareRes.Header.Get("Location"))
	}

	// 7. Unknown session returns 404.
	badRes, err := http.Get(e.srv.URL + previewFramePath + "nonexistent/")
	if err != nil {
		t.Fatal(err)
	}
	badRes.Body.Close()
	if badRes.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 on unknown session, got %d", badRes.StatusCode)
	}
}

func TestPreviewValidationAndSecurity(t *testing.T) {
	e := newEnv(t)

	cases := []struct {
		name string
		body map[string]any
	}{
		{"zero port", map[string]any{"mode": "port", "port": 0}},
		{"port too high", map[string]any{"mode": "port", "port": 70000}},
		{"protocol relative path", map[string]any{"mode": "port", "port": 5173, "path": "//evil.example"}},
		{"absolute url path", map[string]any{"mode": "port", "port": 5173, "path": "http://evil.example/"}},
		{"backslash path", map[string]any{"mode": "port", "port": 5173, "path": `/foo\bar`}},
		{"unknown mode", map[string]any{"mode": "http", "port": 5173}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(tc.body)
			req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/preview/sessions", bytes.NewReader(b))
			req.Header.Set("Authorization", "Bearer "+e.token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: got %d, want 400", tc.name, res.StatusCode)
			}
		})
	}
}

func TestPreviewProjectStaticAndPathTraversal(t *testing.T) {
	e := newEnv(t)

	projRoot := filepath.Join(e.dir, "home", "code", "webapp")
	siteDir := filepath.Join(projRoot, "site")
	if err := os.MkdirAll(siteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte(`<!doctype html><html><head><link rel="stylesheet" href="styles.css"></head><body><h1>Static</h1></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, "styles.css"), []byte(`body { background: url("/img.png"); }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projRoot, ".env"), []byte("API_KEY=supersecret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Secret file outside project root to verify traversal cannot escape.
	outsideSecret := filepath.Join(e.dir, "outside.txt")
	if err := os.WriteFile(outsideSecret, []byte("OUTSIDE_DATA"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Register project.
	addBody, _ := json.Marshal(map[string]any{"root": projRoot, "slug": "webapp"})
	addReq, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/projects", bytes.NewReader(addBody))
	addReq.Header.Set("Authorization", "Bearer "+e.token)
	addRes, err := http.DefaultClient.Do(addReq)
	if err != nil {
		t.Fatal(err)
	}
	addRes.Body.Close()
	if addRes.StatusCode != http.StatusCreated && addRes.StatusCode != http.StatusOK {
		t.Fatalf("add project: %d", addRes.StatusCode)
	}

	// Auto-detect targets lists site/index.html.
	tReq, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/preview/targets?project=webapp", nil)
	tReq.Header.Set("Authorization", "Bearer "+e.token)
	tRes, err := http.DefaultClient.Do(tReq)
	if err != nil {
		t.Fatal(err)
	}
	var targets struct {
		Files []previewFileTarget `json:"files"`
	}
	json.NewDecoder(tRes.Body).Decode(&targets)
	tRes.Body.Close()
	found := false
	for _, f := range targets.Files {
		if f.Entry == "site/index.html" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected site/index.html in targets, got %+v", targets.Files)
	}

	// Refuses creating a project preview targeting .env or traversal outside project.
	for _, badEntry := range []string{".env", "../outside.txt", "../../outside.txt"} {
		b, _ := json.Marshal(map[string]any{"mode": "project", "project": "webapp", "entry": badEntry})
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/preview/sessions", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+e.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusCreated || res.StatusCode == http.StatusOK {
			t.Errorf("bad entry %q should be refused, got %d", badEntry, res.StatusCode)
		}
	}

	// Valid static project session.
	b, _ := json.Marshal(map[string]any{"mode": "project", "project": "webapp", "entry": "site/index.html"})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/preview/sessions", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+e.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sess struct {
		Base string `json:"base"`
		URL  string `json:"url"`
	}
	json.NewDecoder(res.Body).Decode(&sess)
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create static session: %d", res.StatusCode)
	}

	// Serve index.html with inspector injected.
	rHTML, err := http.Get(e.srv.URL + sess.URL)
	if err != nil {
		t.Fatal(err)
	}
	hb, _ := io.ReadAll(rHTML.Body)
	rHTML.Body.Close()
	if rHTML.StatusCode != 200 || !strings.Contains(string(hb), "__TOFU_INSPECTOR_LOADED__") {
		t.Fatalf("static HTML failed: %d", rHTML.StatusCode)
	}

	// Serve sibling styles.css with url(/...) rewritten.
	rCSS, err := http.Get(e.srv.URL + sess.Base + "/styles.css")
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := io.ReadAll(rCSS.Body)
	rCSS.Body.Close()
	if rCSS.StatusCode != 200 || !strings.Contains(string(cb), `url("`+sess.Base+`/img.png")`) {
		t.Fatalf("static CSS failed: %d %s", rCSS.StatusCode, cb)
	}

	// Traversal attempts via preview frame URL MUST be refused (AGENTS.md Rule 5).
	for _, badPath := range []string{"/.env", "/../.env", "/../../outside.txt", "/..%2F..%2Foutside.txt"} {
		rBad, err := http.Get(e.srv.URL + sess.Base + badPath)
		if err != nil {
			t.Fatal(err)
		}
		bb, _ := io.ReadAll(rBad.Body)
		rBad.Body.Close()
		if rBad.StatusCode == 200 || strings.Contains(string(bb), "supersecret") || strings.Contains(string(bb), "OUTSIDE_DATA") {
			t.Errorf("traversal %q leaked data! status=%d body=%s", badPath, rBad.StatusCode, bb)
		}
	}
}
