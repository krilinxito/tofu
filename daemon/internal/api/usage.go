package api

import "net/http"

func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	rep, err := s.Registry.Usage(r.Context(), r.URL.Query().Get("project"), "")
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
