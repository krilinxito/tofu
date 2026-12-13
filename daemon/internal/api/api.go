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

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/ptybridge"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

type Server struct {
	Registry   *session.Registry
	Projects   *project.Manager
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
	const v1 = "/api/v1"
	const agent = v1 + "/sessions/{s}/agents/{a}"
	api := http.NewServeMux()
	api.HandleFunc("GET "+v1+"/device", s.device)

	api.HandleFunc("GET "+v1+"/projects", s.listProjects)
	api.HandleFunc("POST "+v1+"/projects", s.addProject)
	api.HandleFunc("DELETE "+v1+"/projects/{p}", s.removeProject)

	api.HandleFunc("GET "+v1+"/sessions", s.listSessions)
	api.HandleFunc("POST "+v1+"/sessions", s.createSession)
	api.HandleFunc("GET "+v1+"/sessions/{s}", s.getSession)
	api.HandleFunc("PATCH "+v1+"/sessions/{s}", s.patchSession)
	api.HandleFunc("POST "+v1+"/sessions/{s}/end", s.endSession)
	api.HandleFunc("DELETE "+v1+"/sessions/{s}", s.deleteSession)

	api.HandleFunc("POST "+v1+"/sessions/{s}/agents", s.addAgent)
	api.HandleFunc("GET "+agent, s.getAgent)
	api.HandleFunc("DELETE "+agent, s.killAgent)
	api.HandleFunc("POST "+agent+"/input", s.input)
	api.HandleFunc("POST "+agent+"/keys", s.keys)
	api.HandleFunc("GET "+agent+"/screen", s.screen)
	api.HandleFunc("GET "+agent+"/pty", s.pty)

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
	case errors.Is(err, errs.NotFound):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, errs.BadRequest):
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, errs.Conflict):
		writeErr(w, http.StatusConflict, "conflict", err.Error())
	default:
		slog.Error("api", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
	}
}
