package api

import (
	"net/http"
	"strconv"
	"strings"
)

// --- Public API: Project Memory & Async Mailbox (ADR 0031) ---

func (s *Server) listMemories(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, err := s.Registry.SearchMemories(r.Context(), r.PathValue("p"), q.Get("q"), q.Get("topic"), limit)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memories": items})
}

func (s *Server) addMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Topic  string `json:"topic"`
		Key    string `json:"key"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		Author string `json:"author"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	author := strings.TrimSpace(body.Author)
	if author == "" {
		author = "user"
	}
	m, err := s.Registry.AddMemory(r.Context(), r.PathValue("p"), body.Topic, body.Key, body.Title, body.Body, author)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) getMemory(w http.ResponseWriter, r *http.Request) {
	m, err := s.Registry.GetMemory(r.Context(), r.PathValue("p"), r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) deleteMemory(w http.ResponseWriter, r *http.Request) {
	if err := s.Registry.DeleteMemory(r.Context(), r.PathValue("p"), r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listSessionMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	unread := q.Get("unread") == "1" || strings.EqualFold(q.Get("unread"), "true")
	msgs, err := s.Registry.ReadTeamInbox(r.Context(), r.PathValue("s"), q.Get("to"), unread, false, limit)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) addSessionMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To   string `json:"to"`
		Body string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	msg, err := s.Registry.SendTeamMessage(r.Context(), r.PathValue("s"), "user", body.To, body.Body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

// --- Internal CLI/MCP API (loopback + TOFU_TEAM_KEY) ---

func (s *Server) internalMemList(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, err := s.Registry.SearchMemories(r.Context(), ci.Project.ID, q.Get("q"), q.Get("topic"), limit)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memories": items})
}

func (s *Server) internalMemGet(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	m, err := s.Registry.GetMemory(r.Context(), ci.Project.ID, r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) internalMemAdd(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Topic string `json:"topic"`
		Key   string `json:"key"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	m, err := s.Registry.AddMemory(r.Context(), ci.Project.ID, body.Topic, body.Key, body.Title, body.Body, ci.Role)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) internalMemDelete(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	if err := s.Registry.DeleteMemory(r.Context(), ci.Project.ID, r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teamSendMsg(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		To   string `json:"to"`
		Body string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	msg, err := s.Registry.SendTeamMessage(r.Context(), ci.Session.ID, ci.Role, body.To, body.Body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (s *Server) teamInbox(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	q := r.URL.Query()
	all := q.Get("all") == "1" || strings.EqualFold(q.Get("all"), "true")
	ack := q.Get("ack") != "0" && !strings.EqualFold(q.Get("ack"), "false")
	limit, _ := strconv.Atoi(q.Get("limit"))
	msgs, err := s.Registry.ReadTeamInbox(r.Context(), ci.Session.ID, ci.Role, !all, ack, limit)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": ci.Role, "messages": msgs})
}
