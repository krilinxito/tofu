package api

import (
	"errors"
	"net/http"

	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/paired"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Paired devices (ADR 0019): each has its own token, got by redeeming a
// one-time pairing code, and can be revoked alone.

// gate is which tokens work: paired devices' anywhere, the token file only
// from this computer.
func (s *Server) gate() auth.Gate {
	g := auth.Gate{File: s.Auth}
	if s.Paired != nil {
		g.Devices = s.Paired
	}
	return g
}

// newPairCode makes a code for the pairing link and QR code.
func (s *Server) newPairCode(w http.ResponseWriter, r *http.Request) {
	if s.Paired == nil {
		writeErr(w, http.StatusNotImplemented, "unsupported", "this daemon can't pair devices")
		return
	}
	code, exp, err := s.Paired.NewCode()
	if err != nil {
		writeFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"code": code, "expires": exp.UnixMilli()})
}

// redeem exchanges a pairing code for a device token. It takes no token:
// the code is the credential. It runs behind OwnerOnly, so from afar only the
// owner's own devices may try (S3), and here only this computer.
func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	// A page from any other site may send a form here without asking first
	// (CORS lets "simple" requests through); it must not spend the attempts.
	if o := r.Header.Get("Origin"); o != "" && !s.Origins.Allowed(o) {
		writeErr(w, http.StatusForbidden, "forbidden", "origin not allowed")
		return
	}
	var in struct{ Code, Name string }
	if !readJSON(w, r, &in) {
		return
	}
	if s.Paired == nil {
		writeErr(w, http.StatusNotImplemented, "unsupported", "this daemon can't pair devices")
		return
	}
	token, d, err := s.Paired.Redeem(r.Context(), in.Code, in.Name)
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, paired.ErrTooMany):
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "too_many", err.Error())
	case errors.Is(err, paired.ErrBadCode):
		writeErr(w, http.StatusForbidden, "bad_code", err.Error())
	case err != nil:
		writeFail(w, err)
	default:
		writeJSON(w, http.StatusCreated, map[string]any{"token": token, "device": d, "name": s.Device.Name})
	}
}

type deviceView struct {
	store.Device
	// Current is the device asking.
	Current bool `json:"current"`
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	if s.Paired == nil {
		writeJSON(w, http.StatusOK, map[string]any{"devices": []deviceView{}})
		return
	}
	ds, err := s.Paired.List(r.Context())
	if err != nil {
		writeFail(w, err)
		return
	}
	me := auth.DeviceOf(r)
	out := make([]deviceView, 0, len(ds))
	for _, d := range ds {
		out = append(out, deviceView{Device: d, Current: d.ID == me})
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// deviceID reads {id}; "self" is the device asking.
func (s *Server) deviceID(w http.ResponseWriter, r *http.Request) (string, bool) {
	if s.Paired == nil {
		writeErr(w, http.StatusNotFound, "not_found", "no such device")
		return "", false
	}
	id := r.PathValue("id")
	if id == "self" {
		id = auth.DeviceOf(r)
		if id == "" {
			writeErr(w, http.StatusBadRequest, "bad_request", "this computer's own token isn't a paired device")
			return "", false
		}
	}
	return id, true
}

func (s *Server) renameDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := s.deviceID(w, r)
	if !ok {
		return
	}
	var in struct{ Name string }
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Paired.Rename(r.Context(), id, in.Name); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// revokeDevice ends a device's access: its token, open connections, file
// links and phone registration.
func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := s.deviceID(w, r)
	if !ok {
		return
	}
	if err := s.Paired.Revoke(r.Context(), id); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
