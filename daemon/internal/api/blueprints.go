package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Team blueprints (DESIGN §9.7, ADR 0025): this device's, in its database,
// and a project's, in .tofu/blueprints.

func (s *Server) listBlueprints(w http.ResponseWriter, r *http.Request) {
	bs, err := s.Registry.Blueprints(r.Context())
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blueprints": bs})
}

func (s *Server) saveBlueprint(w http.ResponseWriter, r *http.Request) {
	var b store.Blueprint
	if !readJSON(w, r, &b) {
		return
	}
	b, err := s.Registry.SaveBlueprint(r.Context(), r.PathValue("id"), b)
	if err != nil {
		writeFail(w, err)
		return
	}
	status := http.StatusOK
	if r.PathValue("id") == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, b)
}

func (s *Server) deleteBlueprint(w http.ResponseWriter, r *http.Request) {
	if err := s.Registry.DeleteBlueprint(r.Context(), r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) projectBlueprints(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	bs, err := board.ListBlueprints(p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blueprints": bs})
}

// exportBlueprint writes a blueprint into the project, to share it by git.
func (s *Server) exportBlueprint(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	var body struct {
		store.Blueprint
		Replace bool `json:"replace"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	b := body.Blueprint
	if err := session.TidyBlueprint(&b); err != nil {
		writeFail(w, err)
		return
	}
	b, err := board.SaveBlueprint(p.Root, b, body.Replace)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}
