package api

import (
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/files"
)

func (s *Server) projectChanges(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	rep, err := s.changes.Changes(r.Context(), p.ID, p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) resetProjectChanges(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	rep, err := s.changes.Reset(r.Context(), p.ID, p.Root)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) uploadImage(w http.ResponseWriter, r *http.Request) {
	a, err := s.Registry.Agent(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	sess, err := s.Registry.Get(r.Context(), a.SessionID)
	if err != nil {
		writeFail(w, err)
		return
	}
	p, err := s.Projects.Get(r.Context(), sess.ProjectID)
	if err != nil {
		writeFail(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, files.MaxImage))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "image is too large (15 MB max)")
		} else {
			writeErr(w, http.StatusBadRequest, "bad_request", "the image didn't arrive whole")
		}
		return
	}
	rel, err := files.SaveImage(p.Root, a.Cwd, body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": rel, "mention": "@" + rel})
}

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	a, err := s.Registry.Agent(r.Context(), r.PathValue("s"), r.PathValue("a"))
	if err != nil {
		writeFail(w, err)
		return
	}
	sess, err := s.Registry.Get(r.Context(), a.SessionID)
	if err != nil {
		writeFail(w, err)
		return
	}
	p, err := s.Projects.Get(r.Context(), sess.ProjectID)
	if err != nil {
		writeFail(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, files.MaxAttachment))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "file is too large (25 MB max)")
		} else {
			writeErr(w, http.StatusBadRequest, "bad_request", "the file didn't arrive whole")
		}
		return
	}
	rel, err := files.SaveAttachment(p.Root, a.Cwd, r.URL.Query().Get("name"), body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": rel, "mention": "@" + rel})
}

// uploadProjectAttachment saves an attached image, audio, or document directly
// into a registered project's .tofu/attachments/ folder before a session starts.
func (s *Server) uploadProjectAttachment(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, files.MaxAttachment))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "file is too large (25 MB max)")
		} else {
			writeErr(w, http.StatusBadRequest, "bad_request", "the file didn't arrive whole")
		}
		return
	}
	rel, err := files.SaveAttachment(p.Root, p.Root, r.URL.Query().Get("name"), body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": rel, "mention": "@" + rel})
}

func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err == nil {
		err = files.Serve(w, r, p.Root, r.URL.Query().Get("path"))
	}
	if err != nil {
		writeFail(w, err)
	}
}

func (s *Server) searchFiles(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	paths, err := files.SearchPaths(p.Root, r.URL.Query().Get("q"), 50)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paths": nonNil(paths)})
}

func (s *Server) writeFile(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, files.MaxEdit))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "too large to edit")
		} else {
			writeErr(w, http.StatusBadRequest, "bad_request", "the file didn't arrive whole")
		}
		return
	}
	etag, err := files.Write(p.Root, r.URL.Query().Get("path"), r.Header.Get("If-Match"), b)
	if err != nil {
		writeFail(w, err)
		return
	}
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, map[string]string{"etag": etag})
}

// --- secret files (§12 S6) ---

func (s *Server) secrets(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	var f files.SecretFile
	if err == nil {
		f, err = files.Secrets(p.Root, r.URL.Query().Get("path"))
	}
	s.writeSecret(w, f, err)
}

func (s *Server) changeSecret(w http.ResponseWriter, r *http.Request) {
	var c files.SecretChange
	if !readJSON(w, r, &c) {
		return
	}
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	var f files.SecretFile
	if err == nil {
		f, err = files.ChangeSecret(p.Root, r.URL.Query().Get("path"), r.Header.Get("If-Match"), c)
	}
	s.writeSecret(w, f, err)
}

func (s *Server) revealSecret(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Line int `json:"line"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	var v string
	if err == nil {
		v, err = files.Reveal(p.Root, r.URL.Query().Get("path"), r.Header.Get("If-Match"), body.Line)
	}
	s.writeSecret(w, map[string]string{"value": v}, err)
}

func (s *Server) writeSecret(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// --- links ---

// Browsers can't send the token when they play a video or save a file, so a
// client asks for a link to that one file (ADR 0010). It can't be guessed,
// opens nothing else, and stops working an hour after its last use or when
// the token is rotated.

const (
	linkPath = "/api/v1/open/"
	linkLife = time.Hour
	maxLinks = 500
)

type link struct {
	project, path, token string
	expires              time.Time
}

type links struct {
	mu sync.Mutex
	m  map[string]link
}

func (l *links) add(x link) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for id, o := range l.m {
		if now.After(o.expires) || len(l.m) >= maxLinks {
			delete(l.m, id)
		}
	}
	if l.m == nil {
		l.m = map[string]link{}
	}
	id := rand.Text() + rand.Text()
	x.expires = now.Add(linkLife)
	l.m[id] = x
	return id
}

func (l *links) use(id string) (link, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, ok := l.m[id]
	now := time.Now()
	if !ok || now.After(x.expires) {
		return link{}, false
	}
	x.expires = now.Add(linkLife)
	l.m[id] = x
	return x, true
}

func (s *Server) linkFile(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	rel := r.URL.Query().Get("path")
	if err == nil {
		err = files.Servable(p.Root, rel)
	}
	if err != nil {
		writeFail(w, err)
		return
	}
	id := s.links.add(link{project: p.ID, path: rel, token: auth.Presented(r)})
	writeJSON(w, http.StatusCreated, map[string]string{"path": linkPath + id + "/" + url.PathEscape(path.Base(rel))})
}

func (s *Server) linkedFile(w http.ResponseWriter, r *http.Request) {
	x, ok := s.links.use(r.PathValue("link"))
	// The link dies with the token that made it: rotated, or its device
	// revoked; one made with this computer's own token works only here.
	if _, valid := s.gate().Check(x.token, auth.Proxied(r)); !ok || !valid {
		writeErr(w, http.StatusNotFound, "not_found", "this link has expired")
		return
	}
	// The project and path are checked again on every use.
	p, err := s.Projects.Get(r.Context(), x.project)
	if err == nil {
		err = files.Serve(w, r, p.Root, x.path)
	}
	if err != nil {
		writeFail(w, err)
	}
}
