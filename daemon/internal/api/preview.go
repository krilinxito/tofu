package api

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/files"
)

//go:embed inspector.js
var inspectorJS string

const (
	previewFramePath = "/api/v1/p/"
	previewLife      = 2 * time.Hour
	maxPreviews      = 200
	maxRewriteBytes  = 8 << 20 // 8 MiB
	previewHopHeader = "X-Tofu-Preview-Hop"
)

type previewSession struct {
	id      string
	nonce   string
	mode    string // "port" | "project"
	port    int
	project string
	baseDir string // '/'-separated folder inside project root
	entry   string // '/'-separated filename inside baseDir (e.g. "index.html")
	token   string
	expires time.Time
}

type previewStore struct {
	mu sync.Mutex
	m  map[string]previewSession
}

func (p *previewStore) add(ps previewSession) previewSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for id, old := range p.m {
		if now.After(old.expires) || len(p.m) >= maxPreviews {
			delete(p.m, id)
		}
	}
	if p.m == nil {
		p.m = map[string]previewSession{}
	}
	ps.id = rand.Text() + rand.Text()
	ps.nonce = rand.Text()
	ps.expires = now.Add(previewLife)
	p.m[ps.id] = ps
	return ps
}

func (p *previewStore) use(id string) (previewSession, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ps, ok := p.m[id]
	now := time.Now()
	if !ok || now.After(ps.expires) {
		return previewSession{}, false
	}
	ps.expires = now.Add(previewLife)
	p.m[id] = ps
	return ps, true
}

// --- Target auto-detection (GET /api/v1/preview/targets) ---

type previewPortTarget struct {
	Port  int    `json:"port"`
	Label string `json:"label"`
	URL   string `json:"url"`
}

type previewFileTarget struct {
	Entry string `json:"entry"`
	Label string `json:"label"`
}

var commonDevPorts = []struct {
	port  int
	label string
}{
	{5173, "Vite"},
	{5174, "Vite"},
	{3000, "Next / React"},
	{3001, "Dev server"},
	{4321, "Astro"},
	{4173, "Vite preview"},
	{4200, "Angular"},
	{8080, "Dev server"},
	{8000, "Dev server"},
	{5000, "Dev server"},
	{5500, "Live Server"},
	{1234, "Parcel"},
}

func requestPort(r *http.Request) int {
	// Prefer the actual local listening socket port so Tailscale Serve requests
	// (whose Host header omits :47800) still detect Tofu's own port accurately.
	if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && addr != nil {
		if _, portStr, err := net.SplitHostPort(addr.String()); err == nil {
			if n, err := strconv.Atoi(portStr); err == nil && n > 0 {
				return n
			}
		}
	}
	_, portStr, err := net.SplitHostPort(r.Host)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(portStr)
	return n
}

func (s *Server) previewTargets(w http.ResponseWriter, r *http.Request) {
	selfPort := requestPort(r)
	ports := probeLocalPorts(selfPort)

	var htmlFiles []previewFileTarget
	if projID := strings.TrimSpace(r.URL.Query().Get("project")); projID != "" {
		if p, err := s.Projects.Get(r.Context(), projID); err == nil {
			htmlFiles = findProjectHTMLTargets(p.Root)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ports": nonNil(ports),
		"files": nonNil(htmlFiles),
	})
}

func probeLocalPorts(selfPort int) []previewPortTarget {
	type result struct {
		idx int
		t   previewPortTarget
		ok  bool
	}
	ch := make(chan result, len(commonDevPorts))
	for i, c := range commonDevPorts {
		if c.port == selfPort {
			ch <- result{idx: i}
			continue
		}
		go func(idx int, port int, label string) {
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 120*time.Millisecond)
			if err != nil {
				ch <- result{idx: idx}
				return
			}
			conn.Close()
			ch <- result{
				idx: idx,
				ok:  true,
				t: previewPortTarget{
					Port:  port,
					Label: label,
					URL:   fmt.Sprintf("http://localhost:%d", port),
				},
			}
		}(i, c.port, c.label)
	}
	ordered := make([]*previewPortTarget, len(commonDevPorts))
	for range commonDevPorts {
		res := <-ch
		if res.ok {
			t := res.t
			ordered[res.idx] = &t
		}
	}
	var out []previewPortTarget
	for _, item := range ordered {
		if item != nil {
			out = append(out, *item)
		}
	}
	return out
}

func findProjectHTMLTargets(root string) []previewFileTarget {
	candidates := []string{
		"index.html",
		"site/index.html",
		"public/index.html",
		"dist/index.html",
		"docs/index.html",
		"web/index.html",
		"demo/index.html",
	}
	seen := map[string]bool{}
	var out []previewFileTarget
	for _, rel := range candidates {
		if err := files.Servable(root, rel); err == nil {
			seen[rel] = true
			out = append(out, previewFileTarget{Entry: rel, Label: rel})
		}
	}
	// Also surface top-level *.html files in the project root (capped at 6 total).
	if entries, err := files.List(root, "", false); err == nil {
		for _, e := range entries {
			if len(out) >= 6 {
				break
			}
			if e.Type == "file" && !e.Secret && strings.HasSuffix(strings.ToLower(e.Name), ".html") && !seen[e.Path] {
				seen[e.Path] = true
				out = append(out, previewFileTarget{Entry: e.Path, Label: e.Path})
			}
		}
	}
	return out
}

// --- Session creation (POST /api/v1/preview/sessions) ---

func (s *Server) createPreviewSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode    string `json:"mode"`    // "port" | "project"
		Port    int    `json:"port"`    // 1..65535 when mode == "port"
		Path    string `json:"path"`    // optional initial path for port mode, default "/"
		Project string `json:"project"` // project ID when mode == "project"
		Entry   string `json:"entry"`   // relative HTML file when mode == "project"
	}
	if !readJSON(w, r, &body) {
		return
	}

	mode := strings.TrimSpace(body.Mode)
	if mode == "" {
		if body.Port > 0 {
			mode = "port"
		} else if body.Project != "" {
			mode = "project"
		}
	}

	switch mode {
	case "port":
		if body.Port < 1 || body.Port > 65535 {
			writeErr(w, http.StatusBadRequest, "bad_request", "port must be between 1 and 65535")
			return
		}
		if selfPort := requestPort(r); selfPort > 0 && body.Port == selfPort {
			writeErr(w, http.StatusBadRequest, "bad_request", "cannot preview Tofu's own port")
			return
		}
		initPath, err := cleanPreviewPath(body.Path)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		ps := s.previews.add(previewSession{
			mode:  "port",
			port:  body.Port,
			token: auth.Presented(r),
		})
		base := previewFramePath + ps.id
		writeJSON(w, http.StatusCreated, map[string]any{
			"id":     ps.id,
			"nonce":  ps.nonce,
			"mode":   ps.mode,
			"base":   base,
			"url":    base + initPath,
			"target": fmt.Sprintf("http://127.0.0.1:%d%s", ps.port, initPath),
		})

	case "project":
		p, err := s.Projects.Get(r.Context(), strings.TrimSpace(body.Project))
		if err != nil {
			writeFail(w, err)
			return
		}
		entryRel := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(body.Entry), `\`, "/"), "/")
		if entryRel == "" {
			entryRel = "index.html"
		}
		if err := files.Servable(p.Root, entryRel); err != nil {
			writeFail(w, err)
			return
		}
		baseDir := path.Dir(entryRel)
		if baseDir == "." {
			baseDir = ""
		}
		entryFile := path.Base(entryRel)
		ps := s.previews.add(previewSession{
			mode:    "project",
			project: p.ID,
			baseDir: baseDir,
			entry:   entryFile,
			token:   auth.Presented(r),
		})
		base := previewFramePath + ps.id
		writeJSON(w, http.StatusCreated, map[string]any{
			"id":     ps.id,
			"nonce":  ps.nonce,
			"mode":   ps.mode,
			"base":   base,
			"url":    base + "/" + entryFile,
			"target": entryRel,
		})

	default:
		writeErr(w, http.StatusBadRequest, "bad_request", `mode must be "port" or "project"`)
	}
}

func cleanPreviewPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "/", nil
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", fmt.Errorf("path must start with a single /")
	}
	if strings.ContainsAny(raw, "\r\n\\") {
		return "", fmt.Errorf("invalid characters in path")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "", fmt.Errorf("path must be relative to the local server")
	}
	out := u.EscapedPath()
	if out == "" {
		out = "/"
	}
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out, nil
}

// --- Frame serving & reverse proxy (/api/v1/p/{id}/{rest...}) ---

func (s *Server) servePreviewRoot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	target := previewFramePath + id + "/"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusTemporaryRedirect)
}

func (s *Server) servePreview(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(previewHopHeader) != "" {
		writeErr(w, http.StatusBadRequest, "loop_detected", "cannot preview Tofu itself")
		return
	}
	ps, ok := s.previews.use(r.PathValue("id"))
	if _, valid := s.gate().Check(ps.token, auth.Proxied(r)); !ok || !valid {
		writeErr(w, http.StatusNotFound, "not_found", "preview session expired — click Refresh")
		return
	}

	// Allow Tofu's own sandboxed iframe (opaque origin) to frame & load ES modules/assets.
	w.Header().Del("X-Frame-Options")
	w.Header().Set("Content-Security-Policy", s.Origins.PreviewFrameAncestors())
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	prefix := previewFramePath + ps.id
	rest := r.PathValue("rest")

	if ps.mode == "project" {
		s.serveProjectPreview(w, r, ps, prefix, rest)
		return
	}
	s.servePortPreview(w, r, ps, prefix, rest)
}

func (s *Server) serveProjectPreview(w http.ResponseWriter, r *http.Request, ps previewSession, prefix, rest string) {
	p, err := s.Projects.Get(r.Context(), ps.project)
	if err != nil {
		writeFail(w, err)
		return
	}
	if rest == "" || strings.HasSuffix(rest, "/") {
		if rest == "" {
			rest = ps.entry
		} else {
			rest += "index.html"
		}
	}
	// Resolve strictly within the registered project root (AGENTS.md Rule 5).
	rel := rest
	if ps.baseDir != "" {
		rel = ps.baseDir + "/" + rest
	}
	// Reject explicit traversal segments before joining to prevent escaping baseDir unnecessarily,
	// while also relying on files.Resolve as the authoritative boundary check against p.Root.
	if err := files.Servable(p.Root, rel); err != nil {
		writeFail(w, err)
		return
	}
	abs, err := files.Resolve(p.Root, rel)
	if err != nil {
		writeFail(w, err)
		return
	}
	ext := strings.ToLower(filepath.Ext(abs))
	ctype := mime.TypeByExtension(ext)
	if ctype == "" {
		ctype = "application/octet-stream"
	}

	if ext == ".html" || ext == ".htm" || strings.HasPrefix(ctype, "text/html") {
		raw, err := os.ReadFile(abs)
		if err != nil {
			writeFail(w, err)
			return
		}
		rewritten := rewritePreviewHTML(raw, prefix, ps.nonce, 0, "project")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		w.Write(rewritten)
		return
	}

	if ext == ".css" || strings.HasPrefix(ctype, "text/css") {
		raw, err := os.ReadFile(abs)
		if err != nil {
			writeFail(w, err)
			return
		}
		rewritten := rewritePreviewCSS(raw, prefix, 0)
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		w.Write(rewritten)
		return
	}

	if ext == ".js" || ext == ".mjs" || strings.Contains(ctype, "javascript") || strings.Contains(ctype, "ecmascript") {
		if st, err := os.Stat(abs); err == nil && st.Size() <= maxRewriteBytes {
			raw, err := os.ReadFile(abs)
			if err != nil {
				writeFail(w, err)
				return
			}
			rewritten := rewritePreviewJS(raw, prefix, 0)
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			w.Write(rewritten)
			return
		}
	}

	f, err := os.Open(abs)
	if err != nil {
		writeFail(w, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, filepath.Base(abs), st.ModTime(), f)
}

func (s *Server) servePortPreview(w http.ResponseWriter, r *http.Request, ps previewSession, prefix, rest string) {
	targetURL := &url.URL{
		Scheme: "http",
		Host:   fmt.Sprintf("127.0.0.1:%d", ps.port),
	}
	isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")

	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(targetURL)
			pr.Out.Host = targetURL.Host
			pr.Out.URL.Path = "/" + rest
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Set(previewHopHeader, "1")
			if isWS {
				pr.Out.Header.Set("Origin", targetURL.String())
			} else {
				// Request plain uncompressed responses on loopback so HTML/CSS/JS rewriting is exact.
				pr.Out.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// Strip headers that prevent framing or cross-origin module execution in our sandboxed iframe.
			resp.Header.Del("X-Frame-Options")
			resp.Header.Del("Content-Security-Policy")
			resp.Header.Del("Content-Security-Policy-Report-Only")
			resp.Header.Del("Cross-Origin-Resource-Policy")
			resp.Header.Del("Cross-Origin-Embedder-Policy")
			resp.Header.Del("Cross-Origin-Opener-Policy")
			resp.Header.Set("Content-Security-Policy", s.Origins.PreviewFrameAncestors())
			resp.Header.Set("Access-Control-Allow-Origin", "*")

			// Rewrite Location headers on redirects so they stay inside the preview proxy.
			if loc := resp.Header.Get("Location"); loc != "" {
				resp.Header.Set("Location", rewriteLocation(loc, prefix, ps.port))
			}

			if isWS || resp.StatusCode == http.StatusSwitchingProtocols || resp.Body == nil {
				return nil
			}
			// Skip rewriting if upstream still sent compressed bytes.
			if enc := strings.TrimSpace(resp.Header.Get("Content-Encoding")); enc != "" && !strings.EqualFold(enc, "identity") {
				return nil
			}
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			isHTML := strings.Contains(ct, "text/html")
			isCSS := strings.Contains(ct, "text/css")
			isJS := strings.Contains(ct, "javascript") || strings.Contains(ct, "ecmascript") || strings.Contains(ct, "typescript")
			if !isHTML && !isCSS && !isJS {
				return nil
			}

			// Guard body size so huge bundles pass through without buffering or truncation.
			if resp.ContentLength > maxRewriteBytes {
				return nil
			}
			origBody := resp.Body
			raw, err := io.ReadAll(io.LimitReader(origBody, maxRewriteBytes+1))
			if err != nil {
				origBody.Close()
				return err
			}
			if len(raw) > maxRewriteBytes {
				// Too large to rewrite safely: stream the already-read prefix followed
				// by the remainder of origBody verbatim so chunked bundles are never cut off.
				resp.Body = struct {
					io.Reader
					io.Closer
				}{io.MultiReader(bytes.NewReader(raw), origBody), origBody}
				return nil
			}
			origBody.Close()

			var out []byte
			switch {
			case isHTML:
				out = rewritePreviewHTML(raw, prefix, ps.nonce, ps.port, "port")
				resp.Header.Set("Cache-Control", "no-store")
			case isCSS:
				out = rewritePreviewCSS(raw, prefix, ps.port)
			case isJS:
				out = rewritePreviewJS(raw, prefix, ps.port)
			}
			resp.Body = io.NopCloser(bytes.NewReader(out))
			resp.ContentLength = int64(len(out))
			resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
			resp.Header.Del("ETag")
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			rw.Header().Del("X-Frame-Options")
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			rw.WriteHeader(http.StatusBadGateway)
			fmt.Fprintf(rw, `<!doctype html><html><body style="font:14px/1.5 system-ui,sans-serif;padding:28px;background:#faf7f0;color:#2c2925;">
<h3 style="margin:0 0 8px">Nothing listening on localhost:%d</h3>
<p style="margin:0;color:#6c665d">Start your dev server (e.g. <code>pnpm dev</code> or <code>npm run dev</code>) and click Refresh in Tofu Design Canvas.</p>
</body></html>`, ps.port)
		},
	}
	proxy.ServeHTTP(w, r)
}

// --- Lightweight HTML / CSS / JS / Redirect Rewriters ---

var (
	reHTMLAttrDQ    = regexp.MustCompile(`(?i)(\b(?:href|src|action|poster)\s*=\s*)"(/[^"]*)"`)
	reHTMLAttrSQ    = regexp.MustCompile(`(?i)(\b(?:href|src|action|poster)\s*=\s*)'(/[^']*)'`)
	reHeadOpen      = regexp.MustCompile(`(?i)<head\b[^>]*>`)
	reBodyClose     = regexp.MustCompile(`(?i)</body\s*>`)
	reCSSUrlDQ      = regexp.MustCompile(`(?i)url\(\s*"(/[^"]*)"\s*\)`)
	reCSSUrlSQ      = regexp.MustCompile(`(?i)url\(\s*'(/[^']*)'\s*\)`)
	reCSSUrlBare    = regexp.MustCompile(`(?i)url\(\s*(/[^)"'\s]+)\s*\)`)
	reCSSImportDQ   = regexp.MustCompile(`(?i)(@import\s+)"(/[^"]*)"`)
	reCSSImportSQ   = regexp.MustCompile(`(?i)(@import\s+)'(/[^']*)'`)
	reJSImportDQ    = regexp.MustCompile(`(\b(?:from|import)\s*)"(/[^"\r\n]*)"`)
	reJSImportSQ    = regexp.MustCompile(`(\b(?:from|import)\s*)'(/[^'\r\n]*)'`)
	reJSDynImportDQ = regexp.MustCompile(`(\bimport\s*\(\s*)"(/[^"\r\n]*)"`)
	reJSDynImportSQ = regexp.MustCompile(`(\bimport\s*\(\s*)'(/[^'\r\n]*)'`)
	reInlineScript  = regexp.MustCompile(`(?is)(<script\b[^>]*>)(.*?)(</script>)`)
)

func prefixRootPath(p, prefix string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return p
	}
	if p == prefix || strings.HasPrefix(p, prefix+"/") {
		return p
	}
	return prefix + p
}

func replaceLocalOrigin(s, prefix string, port int) string {
	if port <= 0 {
		return s
	}
	pStr := strconv.Itoa(port)
	s = strings.ReplaceAll(s, "http://localhost:"+pStr, prefix)
	s = strings.ReplaceAll(s, "http://127.0.0.1:"+pStr, prefix)
	return s
}

func rewriteLocation(loc, prefix string, port int) string {
	loc = replaceLocalOrigin(loc, prefix, port)
	if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") {
		return prefixRootPath(loc, prefix)
	}
	return loc
}

func buildHeadShim(prefix, nonce string, port int, mode string) string {
	cfgJSON, _ := json.Marshal(map[string]any{
		"base":  prefix,
		"nonce": nonce,
		"port":  port,
		"mode":  mode,
	})
	return `<script data-tofu-overlay="1">window.__TOFU_PREVIEW__=` + string(cfgJSON) + `;(function(){` +
		`var C=window.__TOFU_PREVIEW__,B=C.base,P=C.port;` +
		`function rw(u){if(typeof u!=='string')return u;` +
		`if(P){u=u.replace('http://localhost:'+P,B).replace('http://127.0.0.1:'+P,B);}` +
		`if(u.length>0&&u[0]==='/'&&u[1]!=='/'&&u.indexOf(B+'/')!==0&&u!==B)return B+u;return u;}` +
		`function rwWS(u){if(typeof u!=='string')return u;try{var x=new URL(u,location.href);` +
		`var sameLocal=P&&((x.hostname==='localhost'||x.hostname==='127.0.0.1')&&String(x.port)===String(P));` +
		`var sameHost=x.host===location.host;` +
		`if(sameLocal||sameHost){var proto=location.protocol==='https:'?'wss:':'ws:';` +
		`var p=x.pathname;if(p.indexOf(B+'/')!==0&&p!==B)p=B+(p[0]==='/'?p:'/'+p);` +
		`return proto+'//'+location.host+p+x.search;}}catch(_){}return u;}` +
		`function mkStore(){var m=Object.create(null);return{get length(){return Object.keys(m).length;},` +
		`key:function(i){return Object.keys(m)[i]||null;},getItem:function(k){return Object.prototype.hasOwnProperty.call(m,k)?m[k]:null;},` +
		`setItem:function(k,v){m[String(k)]=String(v);},removeItem:function(k){delete m[String(k)];},clear:function(){m=Object.create(null);}};}` +
		`try{void window.localStorage.length;}catch(_){try{Object.defineProperty(window,'localStorage',{value:mkStore(),configurable:true});}catch(__){}}` +
		`try{void window.sessionStorage.length;}catch(_){try{Object.defineProperty(window,'sessionStorage',{value:mkStore(),configurable:true});}catch(__){}}` +
		`var ps=history.pushState,rs=history.replaceState;` +
		`function wrapHist(fn){return function(st,t,u){try{return fn.apply(this,arguments);}catch(_){if(typeof u==='string'){window.__TOFU_VIRTUAL_PATH__=u;` +
		`try{window.parent.postMessage({__tofu:true,nonce:C.nonce,type:'tofu:nav',path:u},'*');}catch(__){}}}};}` +
		`try{history.pushState=wrapHist(ps);history.replaceState=wrapHist(rs);}catch(_){}` +
		`if(window.fetch){var of=window.fetch;window.fetch=function(i,init){if(typeof i==='string')i=rw(i);` +
		`else if(i&&typeof Request!=='undefined'&&i instanceof Request){var nu=rw(i.url);if(nu!==i.url)i=new Request(nu,i);}return of.call(this,i,init);};}` +
		`if(window.XMLHttpRequest){var xo=XMLHttpRequest.prototype.open;XMLHttpRequest.prototype.open=function(m,u){arguments[1]=rw(u);return xo.apply(this,arguments);};}` +
		`if(window.WebSocket){var OW=window.WebSocket;window.WebSocket=function(u,p){return p!==undefined?new OW(rwWS(u),p):new OW(rwWS(u));};window.WebSocket.prototype=OW.prototype;}` +
		`var sa=Element.prototype.setAttribute;Element.prototype.setAttribute=function(k,v){if(typeof v==='string'&&(k==='src'||k==='href'||k==='action')){v=rw(v);}return sa.call(this,k,v);};` +
		`function wrapProp(proto,prop){try{var d=Object.getOwnPropertyDescriptor(proto,prop);if(d&&d.set){Object.defineProperty(proto,prop,{get:d.get,set:function(v){d.set.call(this,rw(v));},configurable:true,enumerable:d.enumerable});}}catch(_){}}` +
		`if(window.HTMLScriptElement)wrapProp(HTMLScriptElement.prototype,'src');` +
		`if(window.HTMLLinkElement)wrapProp(HTMLLinkElement.prototype,'href');` +
		`if(window.HTMLImageElement)wrapProp(HTMLImageElement.prototype,'src');` +
		`})();</script>`
}

func replacePair(s string, re *regexp.Regexp, quote, prefix string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		parts := re.FindStringSubmatch(m)
		if len(parts) != 3 {
			return m
		}
		return parts[1] + quote + prefixRootPath(parts[2], prefix) + quote
	})
}

func rewritePreviewHTML(raw []byte, prefix, nonce string, port int, mode string) []byte {
	s := string(raw)
	if port > 0 {
		s = replaceLocalOrigin(s, prefix, port)
	}
	s = replacePair(s, reHTMLAttrDQ, `"`, prefix)
	s = replacePair(s, reHTMLAttrSQ, `'`, prefix)
	// Rewrite root-absolute ES imports inside inline <script> blocks (e.g. Vite/SvelteKit).
	s = reInlineScript.ReplaceAllStringFunc(s, func(block string) string {
		parts := reInlineScript.FindStringSubmatch(block)
		if len(parts) != 4 || strings.TrimSpace(parts[2]) == "" {
			return block
		}
		return parts[1] + string(rewritePreviewJS([]byte(parts[2]), prefix, port)) + parts[3]
	})

	shim := buildHeadShim(prefix, nonce, port, mode)
	if loc := reHeadOpen.FindStringIndex(s); loc != nil {
		s = s[:loc[1]] + shim + s[loc[1]:]
	} else {
		s = shim + s
	}

	safeInspector := strings.ReplaceAll(inspectorJS, "</script>", `<\/script>`)
	inspectorTag := `<script data-tofu-overlay="1">` + safeInspector + `</script>`
	if loc := reBodyClose.FindStringIndex(s); loc != nil {
		s = s[:loc[0]] + inspectorTag + s[loc[0]:]
	} else {
		s = s + inspectorTag
	}
	return []byte(s)
}

func rewritePreviewCSS(raw []byte, prefix string, port int) []byte {
	s := string(raw)
	if port > 0 {
		s = replaceLocalOrigin(s, prefix, port)
	}
	s = reCSSUrlDQ.ReplaceAllStringFunc(s, func(m string) string {
		parts := reCSSUrlDQ.FindStringSubmatch(m)
		if len(parts) != 2 {
			return m
		}
		return `url("` + prefixRootPath(parts[1], prefix) + `")`
	})
	s = reCSSUrlSQ.ReplaceAllStringFunc(s, func(m string) string {
		parts := reCSSUrlSQ.FindStringSubmatch(m)
		if len(parts) != 2 {
			return m
		}
		return `url('` + prefixRootPath(parts[1], prefix) + `')`
	})
	s = reCSSUrlBare.ReplaceAllStringFunc(s, func(m string) string {
		parts := reCSSUrlBare.FindStringSubmatch(m)
		if len(parts) != 2 {
			return m
		}
		return `url(` + prefixRootPath(parts[1], prefix) + `)`
	})
	s = replacePair(s, reCSSImportDQ, `"`, prefix)
	s = replacePair(s, reCSSImportSQ, `'`, prefix)
	return []byte(s)
}

func rewritePreviewJS(raw []byte, prefix string, port int) []byte {
	s := string(raw)
	if port > 0 {
		s = replaceLocalOrigin(s, prefix, port)
	}
	s = replacePair(s, reJSImportDQ, `"`, prefix)
	s = replacePair(s, reJSImportSQ, `'`, prefix)
	s = replacePair(s, reJSDynImportDQ, `"`, prefix)
	s = replacePair(s, reJSDynImportSQ, `'`, prefix)
	return []byte(s)
}
