package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
)

// The reader view's endpoints (DESIGN §9.6, §11.1).

// transcript returns a page of a conversation. With after= and wait= it is
// a long poll: it answers as soon as there is something new.
func (s *Server) transcript(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	offset := func(key string) int64 {
		n, err := strconv.ParseInt(v.Get(key), 10, 64)
		if err != nil || n < 0 {
			return -1
		}
		return n
	}
	limit, _ := strconv.Atoi(v.Get("limit"))
	wait, _ := strconv.Atoi(v.Get("wait"))
	// The daemon stopping ends the wait, like the client going away.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.Ctx, cancel)()
	p, err := s.Registry.Transcript(ctx, r.PathValue("s"), r.PathValue("a"), session.TranscriptQuery{
		Sub: v.Get("sub"), Conversation: v.Get("conversation"), Before: offset("before"), After: offset("after"),
		Limit: limit, Wait: time.Duration(min(max(wait, 0), 60)) * time.Second,
	})
	if ctx.Err() != nil {
		return // nobody is waiting for an answer
	}
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) prompt(w http.ResponseWriter, r *http.Request) {
	p, err := s.Registry.Prompt(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"prompt": p})
}

func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	var a session.Answer
	if !readJSON(w, r, &a) {
		return
	}
	p, err := s.Registry.Answer(context.WithoutCancel(r.Context()), r.PathValue("s"), r.PathValue("a"), a)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"prompt": p})
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	a, err := s.Registry.Resume(context.WithoutCancel(r.Context()), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}
