package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// The board (DESIGN §17): cards and roadmap in the project's .tofu folder.

func (s *Server) projectRoot(w http.ResponseWriter, r *http.Request) (store.Project, bool) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return p, false
	}
	return p, true
}

func (s *Server) listCards(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	cards, err := board.List(p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cards": cards})
}

func (s *Server) getCard(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	c, err := board.Get(p.Root, r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// cardChange is what a client may change on a card; nil keeps it.
type cardChange struct {
	Title         *string   `json:"title"`
	Status        *string   `json:"status"`
	Milestone     *string   `json:"milestone"`
	Body          *string   `json:"body"`
	Role          *string   `json:"role"`
	DependsOn     *[]string `json:"depends_on"`
	VerifyCmd     *string   `json:"verify_cmd"`
	MaxAttempts   *int      `json:"max_attempts"`
	BlockedReason *string   `json:"blocked_reason"`
}

func (c cardChange) apply(x *board.Card) {
	for _, f := range []struct {
		dst *string
		v   *string
	}{
		{&x.Title, c.Title},
		{&x.Status, c.Status},
		{&x.Milestone, c.Milestone},
		{&x.Body, c.Body},
		{&x.Role, c.Role},
		{&x.VerifyCmd, c.VerifyCmd},
		{&x.BlockedReason, c.BlockedReason},
	} {
		if f.v != nil {
			*f.dst = *f.v
		}
	}
	if c.DependsOn != nil {
		x.DependsOn = append([]string(nil), (*c.DependsOn)...)
	}
	if c.MaxAttempts != nil {
		x.MaxAttempts = *c.MaxAttempts
	}
	if c.Status != nil && *c.Status != board.Blocked && c.BlockedReason == nil {
		x.BlockedReason = ""
	}
}

func (s *Server) addCard(w http.ResponseWriter, r *http.Request) {
	var body cardChange
	if !readJSON(w, r, &body) {
		return
	}
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	c := board.Card{Created: time.Now().Format(time.DateOnly)}
	body.apply(&c)
	c, err := board.Create(p.Root, session.NewULID(time.Now()), c)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) putCard(w http.ResponseWriter, r *http.Request) {
	var body cardChange
	if !readJSON(w, r, &body) {
		return
	}
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	c, err := board.Update(p.Root, r.PathValue("id"), r.Header.Get("If-Match"), body.apply)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) deleteCard(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	if err := board.Delete(p.Root, r.PathValue("id"), r.Header.Get("If-Match")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getRoadmap(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	rm, err := board.GetRoadmap(p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rm)
}

func (s *Server) putRoadmap(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	rm, err := board.PutRoadmap(p.Root, r.Header.Get("If-Match"), body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rm)
}

// startCard starts a session from a card: the card's title and notes are the
// agent's task, optionally in a worktree named after it, and the card moves
// to doing with the session linked.
func (s *Server) startCard(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind     string   `json:"kind"`
		Worktree bool     `json:"worktree"`
		WarnPct  *float64 `json:"warn_pct"`
		StopPct  *float64 `json:"stop_pct"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, ok := s.projectRoot(w, r)
	if !ok {
		return
	}
	c, err := board.Get(p.Root, r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	o := session.AddOpts{Kind: body.Kind, Task: c.Title, WarnPct: body.WarnPct, StopPct: body.StopPct}
	if c.Body != "" {
		o.Task += "\n\n" + c.Body
	}
	if body.Worktree {
		if p.VCS != "git" {
			writeFail(w, fmt.Errorf("%w: worktrees need a git project", errs.BadRequest))
			return
		}
		if o.Worktree = project.WorktreeSlug(c.Title); o.Worktree == "" {
			o.Worktree = project.WorktreeSlug("card-" + c.ID)
		}
	}
	if o.Kind == "" || o.Kind == "shell" {
		writeFail(w, fmt.Errorf("%w: a card is started with a coding agent", errs.BadRequest))
		return
	}
	v, err := s.Registry.Create(r.Context(), session.CreateOpts{Project: p.ID, Title: c.Title})
	if err != nil {
		writeFail(w, err)
		return
	}
	a, err := s.Registry.AddAgent(r.Context(), v.ID, o)
	if err != nil {
		// Nothing runs: take the empty session back.
		if _, e := s.Registry.End(r.Context(), v.ID); e == nil {
			s.Registry.Delete(r.Context(), v.ID)
		}
		writeFail(w, err)
		return
	}
	c, err = board.Update(p.Root, c.ID, "", func(x *board.Card) {
		x.Status, x.Session, x.Device = board.Doing, v.ID, s.Device.Name
		if a.Branch != "" {
			x.Branch = a.Branch
		}
	})
	if err != nil {
		slog.Warn("card not updated after its session started", "card", c.ID, "err", err)
	}
	if v, err = s.Registry.Get(r.Context(), v.ID); err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"session": v, "card": c})
}
