package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/board"
)

// --- Public API: Lightweight Project Roles (.tofu/roles/, ADR 0036) ---

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	roles, err := board.ListRoles(p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": nonNil(roles)})
}

func (s *Server) getRole(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	role, err := board.GetRole(p.Root, r.PathValue("slug"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, role)
}

func (s *Server) putRole(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	var body board.RoleFile
	if !readJSON(w, r, &body) {
		return
	}
	body.Slug = r.PathValue("slug")
	saved, err := board.SaveRole(p.Root, body)
	if err != nil {
		writeFail(w, err)
		return
	}
	if saved.NativeAgent && saved.Kind != "" {
		if _, err := board.SyncNativeAgent(p.Root, saved); err != nil {
			writeFail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) deleteRole(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	if err := board.DeleteRole(p.Root, r.PathValue("slug")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Internal Agent API (/internal/roles) for `tofu mcp` (ADR 0036) ---

func (s *Server) internalRolesList(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	roles, err := board.ListRoles(ci.Project.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": nonNil(roles)})
}

func (s *Server) internalRoleGet(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	role, err := board.GetRole(ci.Project.Root, r.PathValue("slug"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, role)
}

func (s *Server) internalRolePut(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body board.RoleFile
	if !readJSON(w, r, &body) {
		return
	}
	body.Slug = r.PathValue("slug")
	saved, err := board.SaveRole(ci.Project.Root, body)
	if err != nil {
		writeFail(w, err)
		return
	}
	if saved.NativeAgent && saved.Kind != "" {
		if _, err := board.SyncNativeAgent(ci.Project.Root, saved); err != nil {
			writeFail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) internalRoleDelete(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	if err := board.DeleteRole(ci.Project.Root, r.PathValue("slug")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
