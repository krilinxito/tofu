package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// --- projects ---

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	ps, err := s.Projects.List(r.Context())
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": nonNil(ps)})
}

func (s *Server) addProject(w http.ResponseWriter, r *http.Request) {
	// Either register an existing folder ({root, slug}) or create a new one
	// inside the home folder ({parent, name, git}).
	var body struct {
		Root   string `json:"root"`
		Slug   string `json:"slug"`
		Parent string `json:"parent"`
		Name   string `json:"name"`
		Git    bool   `json:"git"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	var p store.Project
	var err error
	if body.Name != "" {
		p, err = s.createProject(r, body.Parent, body.Name, body.Git)
	} else {
		p, err = s.Projects.Add(r.Context(), body.Root, body.Slug)
	}
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) createProject(r *http.Request, parent, name string, git bool) (store.Project, error) {
	if s.Home == "" {
		return store.Project{}, fmt.Errorf("%w: folder creation is disabled", errs.Forbidden)
	}
	dir, err := files.ResolveAbs(s.Home, parent)
	if err != nil {
		return store.Project{}, err
	}
	return s.Projects.Create(r.Context(), dir, name, git)
}

func (s *Server) dirs(w http.ResponseWriter, r *http.Request) {
	if s.Home == "" {
		writeFail(w, fmt.Errorf("%w: folder browsing is disabled", errs.Forbidden))
		return
	}
	l, err := files.Dirs(s.Home, r.URL.Query().Get("path"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// patchProject archives a project or brings it back: {archived}.
func (s *Server) patchProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Archived *bool `json:"archived"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Archived == nil {
		writeFail(w, fmt.Errorf("%w: nothing to change", errs.BadRequest))
		return
	}
	p, err := s.Projects.Archive(r.Context(), r.PathValue("p"), *body.Archived)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) removeProject(w http.ResponseWriter, r *http.Request) {
	if err := s.Projects.Remove(r.Context(), r.PathValue("p")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) initProjectGit(w http.ResponseWriter, r *http.Request) {
	p, res, err := s.Projects.InitGit(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": p, "result": res})
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	es, err := files.List(p.Root, r.URL.Query().Get("path"), r.URL.Query().Get("all") == "1")
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": es})
}

// --- sessions ---

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "1"
	vs, err := s.Registry.List(r.Context(), r.URL.Query().Get("project"), all)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": nonNil(vs), "untracked": s.Registry.Untracked()})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var o session.CreateOpts
	if !readJSON(w, r, &o) {
		return
	}
	if p, err := s.Projects.Get(r.Context(), o.Project); err == nil {
		s.changes.EnsureBaseline(p.ID, p.Root)
	}
	v, err := s.Registry.Create(r.Context(), o)
	if err != nil {
		// Also when its first agent failed: the session isn't kept then.
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"session": v})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	v, err := s.Registry.Get(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title        *string              `json:"title"`
		Factory      *store.FactoryConfig `json:"factory"`
		Limits       *session.LimitsPatch `json:"limits"`
		Pinned       *bool                `json:"pinned"`
		SnoozedUntil *int64               `json:"snoozed_until"`
		Settled      *bool                `json:"settled"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	var (
		v   session.View
		err error
	)
	ref := r.PathValue("s")
	hasTriage := body.Pinned != nil || body.SnoozedUntil != nil || body.Settled != nil
	if body.Title != nil {
		v, err = s.Registry.SetTitle(r.Context(), ref, *body.Title)
	}
	if err == nil && body.Factory != nil {
		v, err = s.Registry.SetFactory(r.Context(), ref, body.Factory)
	}
	if err == nil && body.Limits != nil {
		v, err = s.Registry.SetLimits(r.Context(), ref, *body.Limits)
	}
	if err == nil && hasTriage {
		v, err = s.Registry.SetTriage(r.Context(), ref, session.TriagePatch{
			Pinned:       body.Pinned,
			SnoozedUntil: body.SnoozedUntil,
			Settled:      body.Settled,
		})
	}
	if err == nil && body.Title == nil && body.Factory == nil && body.Limits == nil && !hasTriage {
		v, err = s.Registry.Get(r.Context(), ref)
	}
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) catchUp(w http.ResponseWriter, r *http.Request) {
	c, err := s.Registry.CatchUp(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request) {
	v, err := s.Registry.End(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if err := s.Registry.Delete(r.Context(), r.PathValue("s")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- agents ---

func (s *Server) addAgent(w http.ResponseWriter, r *http.Request) {
	var o session.AddOpts
	if !readJSON(w, r, &o) {
		return
	}
	a, err := s.Registry.AddAgent(r.Context(), r.PathValue("s"), o)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) {
	a, err := s.Registry.AgentView(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) patchAgent(w http.ResponseWriter, r *http.Request) {
	var p session.BudgetPatch
	if !readJSON(w, r, &p) {
		return
	}
	a, err := s.Registry.SetBudget(r.Context(), r.PathValue("s"), r.PathValue("a"), p)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) killAgent(w http.ResponseWriter, r *http.Request) {
	a, err := s.Registry.KillAgent(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text   string `json:"text"`
		Submit bool   `json:"submit"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	// A phone losing its connection must not leave half a message typed.
	if err := s.Registry.Input(context.WithoutCancel(r.Context()), r.PathValue("s"), r.PathValue("a"), body.Text, body.Submit); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) keys(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Keys []string `json:"keys"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.Registry.Keys(r.Context(), r.PathValue("s"), r.PathValue("a"), body.Keys); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) screen(w http.ResponseWriter, r *http.Request) {
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if lines <= 0 || lines > 50000 {
		lines = 200
	}
	text, err := s.Registry.Screen(r.Context(), r.PathValue("s"), r.PathValue("a"), lines)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

func (s *Server) pty(w http.ResponseWriter, r *http.Request) {
	a, argv, err := s.Registry.AttachCommand(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	// Same-origin plus the allowed origins (§12 S10) are enforced by Accept.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{auth.WSProtocol}, OriginPatterns: s.Origins.WSPatterns(),
	})
	if err != nil {
		return // Accept already wrote the response
	}
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	slog.Info("pty attach", "agent", a.ID, "mux", a.MuxSession)
	// Serve ends when the client goes away, the daemon stops or the token
	// stops being valid.
	ctx, stop := s.revocable(s.Ctx, r, conn)
	defer stop()
	if err := s.Attach(ctx, conn, argv, cols, rows); err != nil {
		slog.Warn("pty bridge", "agent", a.ID, "err", err)
	}
	slog.Info("pty detach", "agent", a.ID)
}
