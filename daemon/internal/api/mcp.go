package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/integrate"
)

func (s *Server) mcpStatus(w http.ResponseWriter, r *http.Request) {
	if s.MCPStatus == nil {
		writeJSON(w, http.StatusOK, map[string]any{"agents": []integrate.MCPStatus{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": s.MCPStatus(r.Context())})
}

func (s *Server) mcpReconnect(w http.ResponseWriter, r *http.Request) {
	if s.MCPReconnect == nil {
		writeJSON(w, http.StatusOK, map[string]any{"agents": []integrate.MCPStatus{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": s.MCPReconnect(r.Context())})
}

func (s *Server) cliStatus(w http.ResponseWriter, r *http.Request) {
	if s.CLIStatus == nil {
		writeJSON(w, http.StatusOK, map[string]any{"agents": []integrate.CLIStatus{}})
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	refresh := q == "1" || q == "true"
	writeJSON(w, http.StatusOK, map[string]any{"agents": nonNil(s.CLIStatus(r.Context(), refresh))})
}

func (s *Server) cliConnect(w http.ResponseWriter, r *http.Request) {
	if s.CLIConnect == nil {
		writeJSON(w, http.StatusOK, map[string]any{"agents": []integrate.CLIStatus{}})
		return
	}
	var targets []string
	if r.Body != nil {
		var body struct {
			Agent  string   `json:"agent"`
			Agents []string `json:"agents"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && err != io.EOF {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
			return
		}
		if body.Agent != "" {
			targets = append(targets, body.Agent)
		}
		targets = append(targets, body.Agents...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": nonNil(s.CLIConnect(r.Context(), targets))})
}
