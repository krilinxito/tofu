package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/settings"
)

// settingsView is what GET /settings returns: the settings and how they are
// doing right now.
type settingsView struct {
	settings.Settings
	Status settingsStatus `json:"status"`
}

type settingsStatus struct {
	Awake       bool   `json:"awake"`
	AwakeError  string `json:"awake_error,omitempty"`
	NotifyError string `json:"notify_error,omitempty"`
}

func (s *Server) writeSettings(w http.ResponseWriter, x settings.Settings) {
	awake, err := s.Power.Awake()
	writeJSON(w, http.StatusOK, settingsView{x, settingsStatus{awake, err, s.Notifier.Err()}})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	s.writeSettings(w, s.Settings.Get())
}

func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) {
	var p settings.Patch
	if !readJSON(w, r, &p) {
		return
	}
	x, err := s.Settings.Update(r.Context(), p)
	if err != nil {
		writeFail(w, err)
		return
	}
	if p.Budget != (settings.Patch{}).Budget && s.Registry != nil {
		s.Registry.RecheckBudgets(r.Context())
	}
	s.writeSettings(w, x)
}

// testNotify sends a notification so the user can check their phone.
func (s *Server) testNotify(w http.ResponseWriter, r *http.Request) {
	hasPhones := s.Phones != nil && len(s.Phones.List()) > 0
	if s.Settings.Get().Notify.Topic == "" && !hasPhones {
		writeErr(w, http.StatusConflict, "conflict", "turn notifications on first")
		return
	}
	if err := s.Notifier.Test(r.Context()); err != nil {
		writeErr(w, http.StatusBadGateway, "notify", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
