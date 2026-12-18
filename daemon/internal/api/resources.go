package api

import (
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/sysinfo"
)

// deviceResources reports cached CPU, RAM, GPU and MAC info for this machine.
func (s *Server) deviceResources(w http.ResponseWriter, r *http.Request) {
	if s.Resources == nil {
		s.Resources = sysinfo.NewSampler()
	}
	writeJSON(w, http.StatusOK, s.Resources.Snapshot(r.Context()))
}

// sendWOL broadcasts a Wake-on-LAN magic packet on the local network.
func (s *Server) sendWOL(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MAC string `json:"mac"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := sysinfo.SendWOL(body.MAC); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
