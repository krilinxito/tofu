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
)

const (
	eventWriteTimeout = 10 * time.Second
	// eventPing finds clients that vanished (a phone out of coverage).
	eventPing = 25 * time.Second
)

// events streams a snapshot and then every change (DESIGN §11.2).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{auth.WSProtocol}, OriginPatterns: s.Origins.WSPatterns(),
	})
	if err != nil {
		return // Accept already wrote the response
	}
	defer conn.CloseNow()
	ctx, stop := context.WithCancel(s.Ctx)
	defer stop()
	go s.listen(ctx, stop, conn)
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
	ping := time.NewTicker(eventPing)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusGoingAway, "")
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
			if err != nil {
				return
			}
		}
	}
}

// listen reads what clients say: only that the user is there (§14), so their
// phone stays quiet. It ends the stream when the client goes away.
func (s *Server) listen(ctx context.Context, stop context.CancelFunc, conn *websocket.Conn) {
	defer stop()
	conn.SetReadLimit(1024)
	for {
		typ, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			Type string `json:"type"`
		}
		if typ == websocket.MessageText && json.Unmarshal(b, &m) == nil && m.Type == "active" {
			s.Notifier.Active()
		}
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
