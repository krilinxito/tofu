package api

import (
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

// maxTransferUpload bounds incoming project transfer archives (220 MiB).
const maxTransferUpload = 220 << 20

// exportProjectBundle writes a safe .tar.gz archive of the project (skipping
// secrets and heavy build folders; embedding a git bundle when git exists).
func (s *Server) exportProjectBundle(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	tmp, err := os.CreateTemp("", "tofu-export-*.tar.gz")
	if err != nil {
		writeFail(w, err)
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	defer tmp.Close()

	sum, err := project.ExportArchive(r.Context(), p.Root, tmp)
	if err != nil {
		writeFail(w, err)
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		writeFail(w, err)
		return
	}
	st, err := tmp.Stat()
	if err != nil {
		writeFail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+p.ID+`.tar.gz"`)
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("X-Tofu-Files", strconv.Itoa(sum.Files))
	w.Header().Set("X-Tofu-Skipped-Secrets", strconv.Itoa(sum.SkippedSecrets))
	w.Header().Set("X-Tofu-Has-Git-Bundle", strconv.FormatBool(sum.HasGitBundle))
	w.Header().Set("Access-Control-Expose-Headers", "X-Tofu-Files, X-Tofu-Skipped-Secrets, X-Tofu-Has-Git-Bundle")
	w.WriteHeader(http.StatusOK)
	io.Copy(w, tmp)
}

// importProjectBundle unpacks a client-transferred project archive into a safe
// folder inside Home and registers it as a project (ADR 0027).
func (s *Server) importProjectBundle(w http.ResponseWriter, r *http.Request) {
	if s.Home == "" {
		writeFail(w, errs.Forbidden)
		return
	}
	folder := r.URL.Query().Get("folder")
	name := r.URL.Query().Get("name")
	res, err := project.ImportArchive(r.Context(), s.Projects, s.Home, folder, name, http.MaxBytesReader(w, r.Body, maxTransferUpload))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// projectDiff returns unified git diff for the project or a specific worktree.
func (s *Server) projectDiff(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	res, err := project.Diff(r.Context(), p.Root, r.URL.Query().Get("worktree"), r.URL.Query().Get("path"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// mergeWorktree merges a tofu/<name> worktree branch into the project's main branch.
func (s *Server) mergeWorktree(w http.ResponseWriter, r *http.Request) {
	p, err := s.Projects.Get(r.Context(), r.PathValue("p"))
	if err != nil {
		writeFail(w, err)
		return
	}
	var body struct {
		Remove     bool `json:"remove"`
		SkipChecks bool `json:"skip_checks"`
	}
	if r.ContentLength > 0 {
		if !readJSON(w, r, &body) {
			return
		}
	}
	res, err := s.Registry.QueueMerge(r.Context(), p.ID, r.PathValue("name"), session.MergeOpts{Remove: body.Remove, SkipChecks: body.SkipChecks})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
