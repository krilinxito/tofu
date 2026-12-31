package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

// Internal Task Graph API for `tofu tasks` & `tofu mcp` (ADR 0031).

func (s *Server) internalTasksList(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	q := r.URL.Query()
	readyOnly := q.Get("ready") == "1" || strings.EqualFold(q.Get("ready"), "true")
	role := q.Get("role")
	var cards []board.Card
	if readyOnly {
		cards, err = board.Ready(ci.Project.Root, role)
	} else {
		cards, err = board.List(ci.Project.Root)
		if err == nil && strings.TrimSpace(role) != "" {
			want := strings.TrimSpace(role)
			filtered := cards[:0]
			for _, c := range cards {
				if strings.EqualFold(c.Role, want) {
					filtered = append(filtered, c)
				}
			}
			cards = filtered
		}
	}
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": cards})
}

func (s *Server) internalTasksAdd(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Title       string   `json:"title"`
		Body        string   `json:"body"`
		Role        string   `json:"role"`
		DependsOn   []string `json:"depends_on"`
		VerifyCmd   string   `json:"verify_cmd"`
		MaxAttempts int      `json:"max_attempts"`
		Milestone   string   `json:"milestone"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	now := time.Now()
	c, err := board.Create(ci.Project.Root, session.NewULID(now), board.Card{
		Title:       body.Title,
		Body:        body.Body,
		Role:        body.Role,
		DependsOn:   body.DependsOn,
		VerifyCmd:   body.VerifyCmd,
		MaxAttempts: body.MaxAttempts,
		Milestone:   body.Milestone,
		Created:     now.Format("2006-01-02"),
		Status:      board.Todo,
	})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) internalTasksClaim(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	c, err := board.Claim(ci.Project.Root, r.PathValue("id"), ci.Role, ci.Session.ID, ci.Agent.Branch, board.Head(r.Context(), ci.Agent.Cwd))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) internalTasksDone(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Note      string `json:"note"`
		NoChanges bool   `json:"no_changes"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	}
	fallbackCmd := ""
	fallbackMax := 3
	if ci.Session.Factory != nil {
		fallbackCmd = ci.Session.Factory.VerifyCmd
		if ci.Session.Factory.MaxAttempts > 0 {
			fallbackMax = ci.Session.Factory.MaxAttempts
		}
	}
	owns := ""
	if ci.Session.Team != nil {
		for _, m := range ci.Session.Team.Members {
			if strings.EqualFold(m.Role, ci.Role) {
				owns = m.Owns
				break
			}
		}
	}
	res, err := board.CompleteTask(r.Context(), ci.Project.Root, ci.Agent.Cwd, r.PathValue("id"), fallbackCmd, fallbackMax, owns, body.Note,
		board.DoneOpts{NoChanges: body.NoChanges, MustCommit: ci.Session.Factory != nil && ci.Session.Factory.Enabled})
	if err != nil {
		writeFail(w, err)
		return
	}
	if by, checked := verifiedBy(ci.Project.Root, res); checked {
		s.Registry.NoteCheck(r.Context(), ci.Agent.ID, res.Passed, by, res.Tail)
	}
	writeJSON(w, http.StatusOK, res)
}

// verifiedBy says what checked a finished card; nothing did if it has no
// verification and the project no checks.
func verifiedBy(root string, res board.VerifyResult) (by string, checked bool) {
	if !res.Passed || strings.TrimSpace(res.Command) != "" {
		return strings.TrimSpace(res.Command), true
	}
	list, err := board.ListChecks(root)
	return "project checks", err == nil && len(list) > 0
}

func (s *Server) internalTasksBlock(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	c, err := board.Block(ci.Project.Root, r.PathValue("id"), body.Reason)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}
