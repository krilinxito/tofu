package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/cron"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Crons and Recipes endpoints (ADR 0027).

func (s *Server) listCrons(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeJSON(w, http.StatusOK, map[string]any{"crons": []store.Cron{}})
		return
	}
	cs, err := s.Cron.Store.ListCrons(r.Context(), r.URL.Query().Get("project"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"crons": nonNil(cs)})
}

func (s *Server) saveCron(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeFail(w, errs.NotFound)
		return
	}
	var c store.Cron
	if !readJSON(w, r, &c) {
		return
	}
	id := r.PathValue("id")
	now := time.Now().Unix()
	if id != "" {
		old, err := s.Cron.Store.GetCron(r.Context(), id)
		if err != nil {
			writeFail(w, err)
			return
		}
		c.ID = old.ID
		c.CreatedAt = old.CreatedAt
		c.LastRunAt = old.LastRunAt
		c.LastSessionID = old.LastSessionID
		c.LastStatus = old.LastStatus
		c.LastError = old.LastError
	} else {
		c.ID = "cr-" + strings.ToLower(session.NewULID(time.Now())[16:])
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	if err := cron.ValidateCron(&c); err != nil {
		writeFail(w, err)
		return
	}
	if _, err := s.Projects.Get(r.Context(), c.ProjectID); err != nil {
		writeFail(w, err)
		return
	}
	if err := s.Cron.Store.PutCron(r.Context(), c); err != nil {
		writeFail(w, err)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"cron": c})
}

func (s *Server) deleteCron(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeFail(w, errs.NotFound)
		return
	}
	if err := s.Cron.Store.DeleteCron(r.Context(), r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) runCron(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeFail(w, errs.NotFound)
		return
	}
	run, err := s.Cron.RunNow(r.Context(), r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) listCronRuns(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeJSON(w, http.StatusOK, map[string]any{"runs": []store.CronRun{}})
		return
	}
	limit := 20
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 200 {
		limit = v
	}
	runs, err := s.Cron.Store.ListCronRuns(r.Context(), r.PathValue("id"), limit)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": nonNil(runs)})
}

func (s *Server) listRecipes(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeJSON(w, http.StatusOK, map[string]any{"recipes": []store.Recipe{}})
		return
	}
	rs, err := s.Cron.Store.ListRecipes(r.Context())
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": nonNil(rs)})
}

func (s *Server) saveRecipe(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeFail(w, errs.NotFound)
		return
	}
	var rec store.Recipe
	if !readJSON(w, r, &rec) {
		return
	}
	id := r.PathValue("id")
	now := time.Now().Unix()
	if id != "" {
		old, err := s.Cron.Store.GetRecipe(r.Context(), id)
		if err != nil {
			writeFail(w, err)
			return
		}
		rec.ID = old.ID
		rec.CreatedAt = old.CreatedAt
	} else {
		rec.ID = "rc-" + strings.ToLower(session.NewULID(time.Now())[16:])
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	if err := cron.ValidateRecipe(&rec); err != nil {
		writeFail(w, err)
		return
	}
	if err := s.Cron.Store.PutRecipe(r.Context(), rec); err != nil {
		writeFail(w, err)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"recipe": rec})
}

func (s *Server) deleteRecipe(w http.ResponseWriter, r *http.Request) {
	if s.Cron == nil {
		writeFail(w, errs.NotFound)
		return
	}
	if err := s.Cron.Store.DeleteRecipe(r.Context(), r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
