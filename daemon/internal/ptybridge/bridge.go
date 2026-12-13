// Package ptybridge runs a multiplexer attach client inside a PTY (ConPTY on
// Windows) and streams it over a WebSocket (DESIGN §11.2). Closing the
// WebSocket kills only the attach client, never the agent.
package ptybridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"

	pty "github.com/aymanbagabas/go-pty"
	"github.com/coder/websocket"
)

// ClientMsg is a client→server text frame.
type ClientMsg struct {
	T    string `json:"t"` // "in" | "resize"
	D    string `json:"d,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

const (
	minSize = 2
	maxSize = 1000
)

func clamp(n, def int) int {
	if n < minSize || n > maxSize {
		return def
	}
	return n
}

// Serve attaches argv in a new PTY of cols×rows and pumps bytes until
// either side closes. It always closes conn.
func Serve(ctx context.Context, conn *websocket.Conn, argv []string, cols, rows int) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn.SetReadLimit(1 << 20)

	p, err := pty.New()
	if err != nil {
		conn.Close(websocket.StatusInternalError, "pty unavailable")
		return err
	}
	defer p.Close()
	if err := p.Resize(clamp(cols, 120), clamp(rows, 40)); err != nil {
		slog.Debug("initial resize", "err", err)
	}
	cmd := p.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	if err := cmd.Start(); err != nil {
		conn.Close(websocket.StatusInternalError, "attach failed")
		return err
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
		cancel()
	}()
	defer func() {
		select {
		case <-exited:
		default:
			cmd.Process.Kill() // the attach client only
			<-exited
		}
	}()

	// PTY → WS
	outDone := make(chan error, 1)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				if werr := conn.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					outDone <- werr
					return
				}
			}
			if err != nil {
				outDone <- err
				return
			}
		}
	}()

	// WS → PTY
	inDone := make(chan error, 1)
	go func() { inDone <- pumpInput(ctx, conn, p) }()

	var result error
	select {
	case err := <-inDone:
		result = err
	case err := <-outDone:
		if !errors.Is(err, io.EOF) {
			result = err
		}
	case <-ctx.Done():
	}
	cancel()
	conn.Close(websocket.StatusNormalClosure, "")
	if websocket.CloseStatus(result) != -1 || errors.Is(result, context.Canceled) {
		return nil
	}
	return result
}

func pumpInput(ctx context.Context, conn *websocket.Conn, p pty.Pty) error {
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if typ != websocket.MessageText {
			continue
		}
		var m ClientMsg
		if json.Unmarshal(data, &m) != nil {
			continue // parse loosely: ignore bad frames
		}
		switch m.T {
		case "in":
			if _, err := io.WriteString(p, m.D); err != nil {
				return err
			}
		case "resize":
			if m.Cols >= minSize && m.Rows >= minSize && m.Cols <= maxSize && m.Rows <= maxSize {
				p.Resize(m.Cols, m.Rows)
			}
		}
	}
}
