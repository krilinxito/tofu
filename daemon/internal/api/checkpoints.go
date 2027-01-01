package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

func (s *Server) listCheckpoints(w http.ResponseWriter, r *http.Request) {
	cps, err := s.Registry.ListCheckpoints(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": nonNil(cps)})
}

func (s *Server) createCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label string `json:"label"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && err != io.EOF {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
			return
		}
	}
	cp, err := s.Registry.CreateCheckpoint(context.WithoutCancel(r.Context()), r.PathValue("s"), r.PathValue("a"), body.Label)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, cp)
}

func (s *Server) previewCheckpoint(w http.ResponseWriter, r *http.Request) {
	res, err := s.Registry.PreviewCheckpoint(r.Context(), r.PathValue("s"), r.PathValue("a"), r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) restoreCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Clear bool `json:"clear"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && err != io.EOF {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
			return
		}
	}
	res, err := s.Registry.RestoreCheckpoint(context.WithoutCancel(r.Context()), r.PathValue("s"), r.PathValue("a"), r.PathValue("id"), body.Clear)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
