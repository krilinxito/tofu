package api

import (
	"net/http"
	"strconv"
)

func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	rep, err := s.Registry.Usage(r.Context(), r.URL.Query().Get("project"), "")
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// usageRefresh reads the windows that can be read without an agent, then
// answers like GET /usage.
func (s *Server) usageRefresh(w http.ResponseWriter, r *http.Request) {
	if err := s.Registry.RefreshQuota(r.Context()); err != nil {
		writeFail(w, err)
		return
	}
	s.usage(w, r)
}

func (s *Server) usageAudit(w http.ResponseWriter, r *http.Request) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			days = n
		}
	}
	rep, err := s.Registry.Audit(r.Context(), r.URL.Query().Get("project"), days)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// agentUsage is `tofu usage` run by an agent: no token, only from this
// device, and only reading.
func (s *Server) agentUsage(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get(HeaderAgent)
	if id == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "missing "+HeaderAgent)
		return
	}
	rep, err := s.Registry.Usage(r.Context(), "", id)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
