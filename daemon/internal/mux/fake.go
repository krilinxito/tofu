package mux

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Fake is an in-memory Backend for unit tests. One pane per session.
type Fake struct {
	mu       sync.Mutex
	next     int
	sessions map[string]*FakePane
	// Fail, if set, makes every call return it.
	Fail error
}

type FakePane struct {
	Pane
	Opts  NewSessionOpts
	Input []string // SendText/SendKeys calls, in order ("text:..." / "key:...")
	// Screen, if set, draws what Capture returns from the input so far.
	Screen func(input []string) string
}

func NewFake() *Fake { return &Fake{sessions: map[string]*FakePane{}} }

func (f *Fake) Name() string                       { return "fake" }
func (f *Fake) EnsureServer(context.Context) error { return f.Fail }

func (f *Fake) ListPanes(context.Context) ([]Pane, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return nil, f.Fail
	}
	out := make([]Pane, 0, len(f.sessions))
	for _, p := range f.sessions {
		out = append(out, p.Pane)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionName < out[j].SessionName })
	return out, nil
}

func (f *Fake) NewSession(_ context.Context, o NewSessionOpts) (Pane, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return Pane{}, f.Fail
	}
	if _, ok := f.sessions[o.Session]; ok {
		return Pane{}, fmt.Errorf("duplicate session: %s", o.Session)
	}
	f.next++
	cmd := o.Command
	if cmd == "" {
		cmd = "bash"
	}
	p := &FakePane{Opts: o, Pane: Pane{
		SessionID: fmt.Sprintf("$%d", f.next), WindowID: fmt.Sprintf("@%d", f.next), PaneID: fmt.Sprintf("%%%d", f.next),
		SessionName: o.Session, WindowName: o.Window, CurrentCommand: strings.Fields(cmd)[0], PID: 1000 + f.next,
		Width: 80, Height: 24,
	}}
	f.sessions[o.Session] = p
	return p.Pane, nil
}

func (f *Fake) KillSession(_ context.Context, session string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	if _, ok := f.sessions[session]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, session)
	}
	delete(f.sessions, session)
	return nil
}

// byTarget resolves a session name, like the real backends are used.
func (f *Fake) byTarget(target string) (*FakePane, error) {
	if p, ok := f.sessions[target]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrNotFound, target)
}

func (f *Fake) SendKeys(_ context.Context, target string, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.byTarget(target)
	if err != nil {
		return err
	}
	for _, k := range keys {
		p.Input = append(p.Input, "key:"+k)
	}
	return nil
}

func (f *Fake) SendText(_ context.Context, target, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.byTarget(target)
	if err != nil {
		return err
	}
	p.Input = append(p.Input, "text:"+text)
	return nil
}

func (f *Fake) Capture(_ context.Context, target string, _ int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := f.byTarget(target)
	if err != nil {
		return "", err
	}
	if p.Screen != nil {
		return p.Screen(p.Input), nil
	}
	return "screen of " + p.SessionName + "\n" + strings.Join(p.Input, "\n"), nil
}

func (f *Fake) AttachCommand(session string) []string { return []string{"fake-attach", session} }

// --- test helpers ---

// Get returns a copy of a fake session's pane state.
func (f *Fake) Get(session string) (FakePane, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.sessions[session]
	if !ok {
		return FakePane{}, false
	}
	cp := *p
	cp.Input = append([]string(nil), p.Input...)
	return cp, true
}

// Draw sets how a session's screen reacts to input.
func (f *Fake) Draw(session string, screen func(input []string) string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[session].Screen = screen
}

// Remove simulates a session disappearing (agent exited, server killed).
func (f *Fake) Remove(session string) {
	f.mu.Lock()
	delete(f.sessions, session)
	f.mu.Unlock()
}

// Add inserts a pane created outside Tofu's control, e.g. by the user,
// or one that survived a daemon restart.
func (f *Fake) Add(p Pane) {
	f.mu.Lock()
	f.sessions[p.SessionName] = &FakePane{Pane: p}
	f.mu.Unlock()
}

// Renumber simulates a multiplexer server restart: all IDs change.
func (f *Fake) Renumber() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.sessions {
		f.next++
		p.SessionID, p.WindowID, p.PaneID = fmt.Sprintf("$%d", f.next), fmt.Sprintf("@%d", f.next), fmt.Sprintf("%%%d", f.next)
	}
}
