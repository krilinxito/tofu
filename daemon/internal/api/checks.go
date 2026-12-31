package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/board"
)

// --- Public API: Deterministic Project Checks (.tofu/checks/, ADR 0038) ---

func (s *Server) listChecks(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	checks, err := board.ListChecks(p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checks": nonNil(checks)})
}

func (s *Server) getCheck(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	c, err := board.GetCheck(p.Root, r.PathValue("name"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) putCheck(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	saved, err := board.WriteCheck(p.Root, r.PathValue("name"), body.Body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) deleteCheck(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	if err := board.DeleteCheck(p.Root, r.PathValue("name")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) runChecks(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if r.ContentLength > 0 {
		if !readJSON(w, r, &body) {
			return
		}
	}
	rep, err := board.RunChecks(r.Context(), p.Root, p.Root, body.Name)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// --- Internal Agent API (/internal/checks) ---

func (s *Server) internalChecksRun(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if r.ContentLength > 0 {
		if !readJSON(w, r, &body) {
			return
		}
	}
	workDir := ci.Agent.Cwd
	if workDir == "" {
		workDir = ci.Project.Root
	}
	rep, err := board.RunChecks(r.Context(), ci.Project.Root, workDir, body.Name)
	if err != nil {
		writeFail(w, err)
		return
	}
	if body.Name == "" && len(rep.Checks) > 0 { // one check alone doesn't vouch for the task
		_, tail := rep.FailureSummary()
		s.Registry.NoteCheck(r.Context(), ci.Agent.ID, rep.Passed, "project checks", tail)
	}
	writeJSON(w, http.StatusOK, rep)
}
