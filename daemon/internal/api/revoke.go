package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/auth"
)

// tokenRecheck is how often an open WebSocket checks that the token it was
// opened with still works. `tofu token rotate` runs in another process and
// only changes the file, so the daemon has to look (DESIGN §12 S2).
const tokenRecheck = 2 * time.Second

// errRevoked ends a connection whose token stopped being valid.
var errRevoked = errors.New("token no longer valid")

// revocable returns a context for a WebSocket that ends, and closes the
// connection, within the recheck interval once its token is no longer valid:
// the token file rotated, or the paired device revoked (ADR 0019).
// Only the connection ends: a PTY bridge then stops its attach client, never
// the agent (rule 3).
func (s *Server) revocable(parent context.Context, r *http.Request, conn *websocket.Conn) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	token, remote := auth.Presented(r), auth.Proxied(r)
	gate := s.gate()
	every := s.TokenRecheck
	if every <= 0 {
		every = tokenRecheck
	}
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, ok := gate.Check(token, remote); !ok {
					cancel(errRevoked)
					// Close waits for the client's answer; the handlers end anyway.
					conn.Close(websocket.StatusPolicyViolation, errRevoked.Error())
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(context.Canceled) }
}
