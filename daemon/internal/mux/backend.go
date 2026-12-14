// Package mux talks to the terminal multiplexer that owns agent processes
// (DESIGN §8). Tofu gives every agent session its own multiplexer session
// with a single window (ADR 0002).
package mux

import (
	"context"
	"errors"
)

type Backend interface {
	Name() string // "psmux" | "tmux"
	// EnsureServer checks the binary works and writes Tofu's mux config.
	// The server itself starts with the first NewSession.
	EnsureServer(ctx context.Context) error
	ListPanes(ctx context.Context) ([]Pane, error)
	NewSession(ctx context.Context, o NewSessionOpts) (Pane, error)
	KillSession(ctx context.Context, session string) error
	// target is a session name. psmux numbers panes per session, so a bare
	// pane ID like %1 is ambiguous across sessions (ADR 0002).
	SendKeys(ctx context.Context, target string, keys ...string) error
	SendText(ctx context.Context, target, text string) error
	// Capture returns the visible screen plus `history` lines above it.
	Capture(ctx context.Context, target string, history int) (string, error)
	// AttachCommand is the argv that attaches a client to a session;
	// the PTY bridge runs it inside a pseudo-terminal.
	AttachCommand(session string) []string
}

type Pane struct {
	SessionID      string // $1
	WindowID       string // @1
	PaneID         string // %1, unique only within its session on psmux
	SessionName    string
	WindowName     string
	CurrentCommand string
	PID            int
	Dead           bool
	Activity       int64 // unix seconds, 0 if unknown
	Width, Height  int
}

type NewSessionOpts struct {
	Session string            // multiplexer session name
	Window  string            // window name
	Cwd     string            // native path
	Env     map[string]string // set in the pane's environment
	Command string            // empty = default shell
}

var ErrNotFound = errors.New("mux: not found")
