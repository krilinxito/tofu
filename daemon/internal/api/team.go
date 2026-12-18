package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// HeaderKey carries TOFU_TEAM_KEY, which `tofu team` sends with its agent id
// (ADR 0024).
const HeaderKey = "X-Tofu-Key"

// Model is one model an agent can be started with.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Base and Effort, for a model that is one effort of another: agy lists
	// "Gemini 4 Neon (High)" and its other efforts as models of their own.
	Base   string `json:"base,omitempty"`
	Effort string `json:"effort,omitempty"`
}

func caller(r *http.Request) (string, string) {
	return r.Header.Get(HeaderAgent), r.Header.Get(HeaderKey)
}

// teamList is `tofu team list`.
func (s *Server) teamList(w http.ResponseWriter, r *http.Request) {
	id, key := caller(r)
	v, err := s.Registry.Team(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// teamAsk is `tofu team ask <role|agent> <task>`.
func (s *Server) teamAsk(w http.ResponseWriter, r *http.Request) {
	var body struct{ To, Text string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	h, err := s.Registry.Ask(r.Context(), id, key, body.To, body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamWait is `tofu team wait <handoff>`.
func (s *Server) teamWait(w http.ResponseWriter, r *http.Request) {
	timeout := 5 * time.Minute
	if v, err := strconv.Atoi(r.URL.Query().Get("timeout")); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Second
	}
	id, key := caller(r)
	h, reply, err := s.Registry.Wait(r.Context(), id, key, r.URL.Query().Get("id"), timeout)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoff": h, "reply": reply})
}

// teamStop is `tofu team stop <agent>`.
func (s *Server) teamStop(w http.ResponseWriter, r *http.Request) {
	var body struct{ Agent string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	if err := s.Registry.StopMember(r.Context(), id, key, body.Agent); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approveHandoff lets the user send (maybe edited) or refuse a handoff to a
// Claude agent.
func (s *Server) approveHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approve *bool  `json:"approve"`
		Text    string `json:"text"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Approve == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "approve is required")
		return
	}
	h, err := s.Registry.Approve(r.Context(), r.PathValue("s"), r.PathValue("h"), *body.Approve, body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// relayHandoff updates a cross-device remote handoff from the user's client
// (ADR 0027): links the remote session/agent, updates status and delivers the
// remote reply back to `tofu team wait`.
func (s *Server) relayHandoff(w http.ResponseWriter, r *http.Request) {
	var body session.RelayUpdate
	if !readJSON(w, r, &body) {
		return
	}
	h, err := s.Registry.RelayHandoff(r.Context(), r.PathValue("s"), r.PathValue("h"), body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// updateTeam edits a running orchestra session's org chart.
func (s *Server) updateTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Team    *store.Team       `json:"team"`
		Renames map[string]string `json:"renames"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Team == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "team is required")
		return
	}
	v, err := s.Registry.UpdateTeam(r.Context(), r.PathValue("s"), *body.Team, body.Renames)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// listModels lists what an agent kind can be started with.
func (s *Server) listModels(w http.ResponseWriter, r *http.Request) {
	if s.Models == nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": []Model{}})
		return
	}
	ms, err := s.Models(r.Context(), r.PathValue("kind"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": ms})
}
