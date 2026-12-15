package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/project"
)

func (s *Server) listWorktrees(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	list, err := project.ListWorktrees(r.Context(), p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"worktrees": list})
}

func (s *Server) addWorktree(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	wt, err := project.AddWorktree(r.Context(), p.Root, body.Name)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, wt)
}

func (s *Server) removeWorktree(w http.ResponseWriter, r *http.Request) {
	err := s.Registry.RemoveWorktree(r.Context(), r.PathValue("p"), r.PathValue("name"), r.URL.Query().Get("force") == "1")
	if err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
