package api

import (
	"errors"
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/notify"
)

// Phones with the Tofu app get notifications by push (ADR 0014).

type phoneView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Server) listPhones(w http.ResponseWriter, r *http.Request) {
	out := []phoneView{}
	if s.Phones != nil {
		for _, p := range s.Phones.List() {
			out = append(out, phoneView{notify.PhoneID(p.Endpoint), p.Name})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"phones": out})
}

// addPhone registers the app's push endpoint. With test, the phone buzzes
// once, so the user knows it works.
func (s *Server) addPhone(w http.ResponseWriter, r *http.Request) {
	var p struct {
		notify.Phone
		Test bool `json:"test"`
	}
	if !readJSON(w, r, &p) {
		return
	}
	if s.Phones == nil {
		writeErr(w, http.StatusNotImplemented, "unsupported", "this daemon can't send to phones")
		return
	}
	// Revoking the device that registered it forgets it (ADR 0019).
	p.Paired = auth.DeviceOf(r)
	id, err := s.Phones.Add(r.Context(), p.Phone)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	res := map[string]any{"id": id}
	if p.Test {
		if err := s.Notifier.TestPhone(r.Context(), p.Phone); err != nil {
			if errors.Is(err, notify.ErrGone) {
				s.Phones.Forget(p.Endpoint)
			}
			res["error"] = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) vapidKey(w http.ResponseWriter, _ *http.Request) {
	if s.VAPIDPublic == "" {
		writeErr(w, http.StatusNotImplemented, "unsupported", "VAPID web push is not configured on this daemon")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"public_key": s.VAPIDPublic})
}

func (s *Server) removePhone(w http.ResponseWriter, r *http.Request) {
	if s.Phones == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ok, err := s.Phones.Remove(r.Context(), r.PathValue("id"))
	if err != nil {
		writeFail(w, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "no such phone")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
