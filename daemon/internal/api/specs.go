package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/board"
)

// --- Public API: Lightweight Project Specs (.tofu/specs/, ADR 0033) ---

func (s *Server) listSpecs(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	specs, err := board.ListSpecs(p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"specs": nonNil(specs)})
}

func (s *Server) getSpec(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	spec, err := board.GetSpec(p.Root, r.PathValue("slug"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, spec)
}

func (s *Server) putSpec(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Title  string `json:"title"`
		Status string `json:"status"`
		Body   string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	saved, err := board.SaveSpec(p.Root, board.Spec{
		Slug:   r.PathValue("slug"),
		Title:  body.Title,
		Status: body.Status,
		Body:   body.Body,
	})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) deleteSpec(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	if err := board.DeleteSpec(p.Root, r.PathValue("slug")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Internal Agent API (/internal/specs) ---

func (s *Server) internalSpecsList(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	specs, err := board.ListSpecs(ci.Project.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"specs": nonNil(specs)})
}

func (s *Server) internalSpecGet(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	spec, err := board.GetSpec(ci.Project.Root, r.PathValue("slug"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, spec)
}

func (s *Server) internalSpecPut(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Title  string `json:"title"`
		Status string `json:"status"`
		Body   string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	saved, err := board.UpdateSpec(ci.Project.Root, board.Spec{
		Slug:   r.PathValue("slug"),
		Title:  body.Title,
		Status: body.Status,
		Body:   body.Body,
	})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
