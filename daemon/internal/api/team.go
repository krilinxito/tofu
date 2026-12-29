package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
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

// teamAsk is `tofu team ask [--fresh] [--worktree W] <role|agent> <task>`.
func (s *Server) teamAsk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To       string `json:"to"`
		Text     string `json:"text"`
		Fresh    bool   `json:"fresh"`
		Worktree string `json:"worktree"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	h, err := s.Registry.AskWithOpts(r.Context(), id, key, session.AskOpts{
		To: body.To, Text: body.Text, Fresh: body.Fresh, Worktree: body.Worktree,
	})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamWait is `tofu team wait <handoff...> [--any]`.
func (s *Server) teamWait(w http.ResponseWriter, r *http.Request) {
	timeout := 5 * time.Minute
	if v, err := strconv.Atoi(r.URL.Query().Get("timeout")); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Second
	}
	id, key := caller(r)
	q := r.URL.Query()
	if raw := strings.TrimSpace(q.Get("ids")); raw != "" {
		ids := strings.Split(raw, ",")
		anyDone := q.Get("any") == "1" || strings.EqualFold(q.Get("any"), "true")
		res, err := s.Registry.WaitMany(r.Context(), id, key, ids, anyDone, timeout)
		if err != nil {
			writeFail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": res})
		return
	}
	h, reply, err := s.Registry.Wait(r.Context(), id, key, q.Get("id"), timeout)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoff": h, "reply": reply})
}

// teamClear is `tofu team clear <agent>`.
func (s *Server) teamClear(w http.ResponseWriter, r *http.Request) {
	var body struct{ Agent string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	if err := s.Registry.ClearMember(r.Context(), id, key, body.Agent); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamCancel is `tofu team cancel <handoff>`.
func (s *Server) teamCancel(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	h, err := s.Registry.CancelHandoff(r.Context(), id, key, body.ID)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamDiff is `tofu team diff <handoff|agent|worktree> [path]`.
func (s *Server) teamDiff(w http.ResponseWriter, r *http.Request) {
	id, key := caller(r)
	q := r.URL.Query()
	res, err := s.Registry.TeamDiff(r.Context(), id, key, q.Get("target"), q.Get("path"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// teamMerge is `tofu team merge <handoff|agent|worktree> [--remove] [--skip-checks]`.
func (s *Server) teamMerge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target     string `json:"target"`
		Remove     bool   `json:"remove"`
		SkipChecks bool   `json:"skip_checks"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	res, err := s.Registry.TeamMergeWithOpts(r.Context(), id, key, body.Target, body.Remove, body.SkipChecks)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// teamAddNote is `tofu team note "<text>"`.
func (s *Server) teamAddNote(w http.ResponseWriter, r *http.Request) {
	var body struct{ Text string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := caller(r)
	n, err := s.Registry.AddTeamNote(r.Context(), id, key, body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// teamDeleteNote is `tofu team note rm <id>`.
func (s *Server) teamDeleteNote(w http.ResponseWriter, r *http.Request) {
	id, key := caller(r)
	if err := s.Registry.DeleteTeamNote(r.Context(), id, key, r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addSessionNote lets the user pin a note on a team session's shared board.
func (s *Server) addSessionNote(w http.ResponseWriter, r *http.Request) {
	var body struct{ Text string }
	if !readJSON(w, r, &body) {
		return
	}
	n, err := s.Registry.AddSessionNote(r.Context(), r.PathValue("s"), body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// deleteSessionNote lets the user remove a note from a team session's board.
func (s *Server) deleteSessionNote(w http.ResponseWriter, r *http.Request) {
	if err := s.Registry.DeleteSessionNote(r.Context(), r.PathValue("s"), r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

// teamStart is `tofu team start <blueprint> [--reason "..."]` (ADR 0029).
func (s *Server) teamStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Blueprint string `json:"blueprint"`
		Reason    string `json:"reason"`
		Timeout   int    `json:"timeout"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	timeout := 5 * time.Minute
	if body.Timeout > 0 {
		timeout = time.Duration(body.Timeout) * time.Second
	}
	id, key := caller(r)
	res, err := s.Registry.StartTeam(r.Context(), id, key, body.Blueprint, body.Reason, timeout)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// teamDisband is `tofu team disband` (ADR 0029).
func (s *Server) teamDisband(w http.ResponseWriter, r *http.Request) {
	id, key := caller(r)
	if err := s.Registry.DisbandTeam(r.Context(), id, key); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approveTeamStart lets the user approve or decline a pending temporary team
// activation request, optionally enabling auto-start for future requests.
func (s *Server) approveTeamStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approve    *bool `json:"approve"`
		AlwaysAuto bool  `json:"always_auto"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Approve == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "approve is required")
		return
	}
	if *body.Approve && body.AlwaysAuto && s.Settings != nil {
		var p settings.Patch
		on := true
		p.Teams.AutoStart = &on
		if _, err := s.Settings.Update(r.Context(), p); err != nil {
			writeFail(w, err)
			return
		}
	}
	v, err := s.Registry.ApproveTeamStart(r.Context(), r.PathValue("s"), *body.Approve)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// disbandSessionTeam lets the user disband a temporary team from the UI.
func (s *Server) disbandSessionTeam(w http.ResponseWriter, r *http.Request) {
	v, err := s.Registry.DisbandSessionTeam(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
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

// pauseTeam toggles soft pause on an orchestra session so the user can
// intervene with a worker without orchestrator/lead interruptions.
func (s *Server) pauseTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused *bool `json:"paused"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Paused == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "paused is required")
		return
	}
	v, err := s.Registry.SetTeamPaused(r.Context(), r.PathValue("s"), *body.Paused)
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
