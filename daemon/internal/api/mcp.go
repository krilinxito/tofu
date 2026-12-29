package api

import (
	"net/http"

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
