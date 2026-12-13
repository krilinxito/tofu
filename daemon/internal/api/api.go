// Package api serves Tofu's REST and WebSocket API (DESIGN §11).
package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"runtime"
	"strconv"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/ptybridge"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

type Server struct {
	Registry   *session.Registry
	Store      *store.Store
	Auth       *auth.Store
	OwnerLogin string
	Device     DeviceInfo
	// Ctx ends PTY bridges when the daemon shuts down.
	Ctx context.Context
	// Attach serves a PTY bridge; replaced in tests.
	Attach func(ctx context.Context, conn *websocket.Conn, argv []string, cols, rows int) error
}

type DeviceInfo struct {
	Name    string   `json:"name"`
	OS      string   `json:"os"`
	Version string   `json:"version"`
	Tags    []string `json:"tags"`
	Mux     string   `json:"mux"`
	Agents  []string `json:"agents"`
}

//go:embed devui
var devUI embed.FS

func (s *Server) Handler() http.Handler {
	if s.Ctx == nil {
		s.Ctx = context.Background()
	}
	if s.Attach == nil {
		s.Attach = ptybridge.Serve
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/device", s.device)
	api.HandleFunc("GET /api/v1/projects", s.projects)
	api.HandleFunc("GET /api/v1/sessions", s.listSessions)
	api.HandleFunc("POST /api/v1/sessions", s.createSession)
	api.HandleFunc("GET /api/v1/sessions/{s}", s.getSession)
	api.HandleFunc("PATCH /api/v1/sessions/{s}", s.patchSession)
	api.HandleFunc("DELETE /api/v1/sessions/{s}", s.deleteSession)
	api.HandleFunc("POST /api/v1/sessions/{s}/input", s.input)
	api.HandleFunc("POST /api/v1/sessions/{s}/keys", s.keys)
	api.HandleFunc("GET /api/v1/sessions/{s}/screen", s.screen)
	api.HandleFunc("GET /api/v1/sessions/{s}/pty", s.pty)
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "no such endpoint")
	})

	root := http.NewServeMux()
	root.Handle("/api/", auth.Middleware(s.Auth, s.OwnerLogin, api))
	// The Phase 1 debug page holds no data; everything it shows comes from
	// the authenticated API. Replaced by the web/ app in Phase 2.
	ui, _ := fs.Sub(devUI, "devui")
	root.Handle("/", http.FileServerFS(ui))
	return securityHeaders(root)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) device(w http.ResponseWriter, r *http.Request) {
	d := s.Device
	d.OS = runtime.GOOS
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) projects(w http.ResponseWriter, r *http.Request) {
	ps, err := s.Store.ListProjects(r.Context())
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": nonNil(ps)})
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "1"
	xs, err := s.Registry.List(r.Context(), r.URL.Query().Get("project"), all)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": nonNil(xs), "untracked": nonNil(s.Registry.Untracked())})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var o session.CreateOpts
	if !readJSON(w, r, &o) {
		return
	}
	x, err := s.Registry.Create(r.Context(), o)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	x, err := s.Registry.Get(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title *string `json:"title"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	x, err := s.Registry.Get(r.Context(), r.PathValue("s"))
	if err == nil && body.Title != nil {
		x, err = s.Registry.SetTitle(r.Context(), x.ID, *body.Title)
	}
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	x, err := s.Registry.Kill(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text   string `json:"text"`
		Submit bool   `json:"submit"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.Registry.Input(r.Context(), r.PathValue("s"), body.Text, body.Submit); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) keys(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Keys []string `json:"keys"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.Registry.Keys(r.Context(), r.PathValue("s"), body.Keys); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) screen(w http.ResponseWriter, r *http.Request) {
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if lines <= 0 || lines > 50000 {
		lines = 200
	}
	text, err := s.Registry.Screen(r.Context(), r.PathValue("s"), lines)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

func (s *Server) pty(w http.ResponseWriter, r *http.Request) {
	x, argv, err := s.Registry.AttachCommand(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	// Same-origin is enforced by websocket.Accept (no OriginPatterns).
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{auth.WSProtocol}})
	if err != nil {
		return // Accept already wrote the response
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	slog.Info("pty attach", "session", x.ID, "mux", x.MuxSession)
	// Serve ends when the client goes away or the daemon stops.
	if err := s.Attach(s.Ctx, conn, argv, cols, rows); err != nil {
		slog.Warn("pty bridge", "session", x.ID, "err", err)
	}
	slog.Info("pty detach", "session", x.ID)
}

// --- helpers ---

func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func writeFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, session.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, session.ErrBadRequest):
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, session.ErrSessionGone):
		writeErr(w, http.StatusConflict, "session_ended", err.Error())
	default:
		slog.Error("api", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
	}
}
