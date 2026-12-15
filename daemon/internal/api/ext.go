package api

import (
	"encoding/json"
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/ext"
)

// Extension sharing (DESIGN §19.1, ADR 0013). The client carries an
// export from one daemon to another; daemons never talk to each other.

// maxExt fits a skill of 5 MB once base64 has grown it.
const maxExt = 8 << 20

func (s *Server) listExtensions(w http.ResponseWriter, r *http.Request) {
	if s.Ext == nil {
		writeFail(w, errs.NotFound)
		return
	}
	items, err := s.Ext.List(r.Context(), s.Ext.Marks())
	if err != nil {
		writeFail(w, err)
		return
	}
	agents := []string{}
	for _, a := range ext.Agents {
		if s.Ext.Installed == nil || s.Ext.Installed(a) {
			agents = append(agents, a)
		}
	}
	if items == nil {
		items = []ext.Item{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": agents, "items": items})
}

func (s *Server) getExtension(w http.ResponseWriter, r *http.Request) {
	if s.Ext == nil {
		writeFail(w, errs.NotFound)
		return
	}
	ex, err := s.Ext.Get(r.Context(), r.PathValue("agent"), r.PathValue("type"), r.PathValue("name"), s.Ext.Marks())
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ex)
}

func (s *Server) putExtension(w http.ResponseWriter, r *http.Request) {
	if s.Ext == nil {
		writeFail(w, errs.NotFound)
		return
	}
	var in ext.Install
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxExt)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	it, err := s.Ext.Put(r.Context(), r.PathValue("agent"), r.PathValue("type"), r.PathValue("name"), in)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) markExtension(w http.ResponseWriter, r *http.Request) {
	if s.Ext == nil {
		writeFail(w, errs.NotFound)
		return
	}
	var in struct {
		Local bool `json:"local"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Ext.SetLocal(r.PathValue("agent"), r.PathValue("type"), r.PathValue("name"), in.Local); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
