package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/files"
)

const eventWriteTimeout = 10 * time.Second

// eventPing finds clients that vanished (a phone out of coverage), and tells
// clients this device is still there: a {"type":"ping"} message, which
// scripts can see (a WebSocket ping they can't), so a client notices a
// computer that went off the network without closing the stream.
var eventPing = 25 * time.Second

// events streams a snapshot and then every change (DESIGN §11.2).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{auth.WSProtocol}, OriginPatterns: s.Origins.WSPatterns(),
	})
	if err != nil {
		return // Accept already wrote the response
	}
	defer conn.CloseNow()
	ctx, stop := s.revocable(s.Ctx, r, conn)
	defer stop()
	snap, changes, cancel, err := s.Registry.Subscribe(ctx)
	if err != nil {
		slog.Error("events", "err", err)
		conn.Close(websocket.StatusInternalError, "snapshot failed")
		return
	}
	defer cancel()
	send := func(v any) error {
		wctx, done := context.WithTimeout(ctx, eventWriteTimeout)
		defer done()
		return wsjson.Write(wctx, conn, v)
	}
	if send(snap) != nil {
		return
	}
	watch := make(chan watchRequest, 1)
	go s.listen(ctx, stop, conn, watch)
	go s.watchFiles(ctx, watch, send)
	ping := time.NewTicker(eventPing)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			if context.Cause(ctx) != errRevoked {
				conn.Close(websocket.StatusGoingAway, "")
			}
			return
		case e, ok := <-changes:
			if !ok {
				conn.Close(websocket.StatusTryAgainLater, "fell behind")
				return
			}
			if send(e) != nil {
				return
			}
		case <-ping.C:
			pctx, done := context.WithTimeout(ctx, eventWriteTimeout)
			err := conn.Ping(pctx)
			done()
			if err != nil || send(map[string]string{"type": "ping"}) != nil {
				return
			}
		}
	}
}

// listen reads what clients say: that the user is there (§14), so their phone
// stays quiet, and which files they have on screen. It ends the stream when
// the client goes away.
func (s *Server) listen(ctx context.Context, stop context.CancelFunc, conn *websocket.Conn, watch chan<- watchRequest) {
	defer stop()
	conn.SetReadLimit(64 << 10)
	for {
		typ, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			Type string `json:"type"`
			watchRequest
		}
		if typ != websocket.MessageText || json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Type {
		case "active":
			s.Notifier.Active()
		case "watch":
			select {
			case watch <- m.watchRequest:
			case <-ctx.Done():
			}
		}
	}
}

// watchRequest is what a client has on screen; each one replaces the last.
type watchRequest struct {
	Project string   `json:"project"`
	Paths   []string `json:"paths"`
}

const (
	watchEvery = time.Second
	maxWatched = 100
)

// fileChanged tells a client that a file, or a folder's listing, changed.
type fileChanged struct {
	Type    string `json:"type"`
	Project string `json:"project"`
	Path    string `json:"path"`
}

// watchFiles looks at what one client has on screen (ADR 0010).
func (s *Server) watchFiles(ctx context.Context, reqs <-chan watchRequest, send func(any) error) {
	var req watchRequest
	seen := map[string]string{}
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case next := <-reqs:
			if next.Project != req.Project {
				clear(seen)
			}
			next.Paths = next.Paths[:min(len(next.Paths), maxWatched)]
			req = next
		case <-tick.C:
		}
		if len(req.Paths) == 0 {
			continue
		}
		p, err := s.Projects.Get(ctx, req.Project)
		if err != nil {
			continue
		}
		now := make(map[string]string, len(req.Paths))
		for _, rel := range req.Paths {
			now[rel] = files.Look(p.Root, rel)
			if old, known := seen[rel]; known && old != now[rel] {
				if send(fileChanged{"file.changed", req.Project, rel}) != nil {
					return
				}
			}
		}
		seen = now
	}
}

func (s *Server) seen(w http.ResponseWriter, r *http.Request) {
	v, err := s.Registry.Seen(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
