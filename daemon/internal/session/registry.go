// Package session keeps the session registry: it creates agent sessions in
// the multiplexer and keeps SQLite in step with what the multiplexer has.
package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// States (DESIGN §10.1). Phase 1 only uses starting, error and ended;
// the rest are driven by hooks from Phase 3.
const (
	StateStarting = "starting"
	StateError    = "error"
	StateEnded    = "ended"
)

var (
	ErrNotFound    = errors.New("session not found")
	ErrBadRequest  = errors.New("bad request")
	ErrSessionGone = errors.New("session has ended")
)

// Deps configures a Registry.
type Deps struct {
	Store  *store.Store
	Mux    mux.Backend
	Device string
	APIURL string
	// Commands maps an enabled agent name to its launch command
	// ("" = the pane's default shell).
	Commands map[string]string
	Now      func() time.Time
}

type Registry struct {
	d  Deps
	mu sync.Mutex // serialises Create, Kill and Reconcile

	umu       sync.Mutex
	untracked []Untracked
}

// Untracked is a pane on Tofu's multiplexer server that no session owns.
type Untracked struct {
	MuxSession string `json:"mux_session"`
	Window     string `json:"window"`
	Pane       string `json:"pane"`
	Command    string `json:"command"`
}

func New(d Deps) *Registry {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Registry{d: d}
}

// MuxName is the multiplexer session name for a session (ADR 0002).
func MuxName(project, id string) string { return "tofu-" + project + "-" + SID6(id) }

// WindowName is the window name inside it (DESIGN §8.4).
func WindowName(agent, id string) string { return agent + "-" + SID6(id) }

type CreateOpts struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Title   string `json:"title,omitempty"`
}

func (r *Registry) Create(ctx context.Context, o CreateOpts) (store.Session, error) {
	cmd, ok := r.d.Commands[o.Agent]
	if !ok {
		return store.Session{}, fmt.Errorf("%w: unknown or disabled agent %q", ErrBadRequest, o.Agent)
	}
	proj, err := r.project(ctx, o.Project)
	if err != nil {
		return store.Session{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.d.Now()
	id, err := r.freshID(ctx, proj.ID, now)
	if err != nil {
		return store.Session{}, err
	}
	x := store.Session{
		ID: id, ProjectID: proj.ID, Agent: o.Agent, Title: o.Title, State: StateStarting,
		MuxSession: MuxName(proj.ID, id), MuxWindow: WindowName(o.Agent, id), Cwd: proj.Root,
		CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}
	if err := r.d.Store.InsertSession(ctx, x); err != nil {
		return store.Session{}, err
	}
	pane, err := r.d.Mux.NewSession(ctx, mux.NewSessionOpts{
		Session: x.MuxSession, Window: x.MuxWindow, Cwd: proj.Root, Command: cmd,
		Env: map[string]string{
			"TOFU_SESSION_ID": id, "TOFU_DEVICE": r.d.Device, "TOFU_PROJECT": proj.ID, "TOFU_API": r.d.APIURL,
		},
	})
	if err != nil {
		x.State, x.EndedAt = StateError, now.Unix()
		r.d.Store.UpdateSession(ctx, x)
		return x, fmt.Errorf("start %s in %s: %w", o.Agent, r.d.Mux.Name(), err)
	}
	x.MuxPane = pane.PaneID
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return x, err
	}
	return x, nil
}

func (r *Registry) project(ctx context.Context, slug string) (store.Project, error) {
	ps, err := r.d.Store.ListProjects(ctx)
	if err != nil {
		return store.Project{}, err
	}
	for _, p := range ps {
		if p.ID == slug {
			return p, nil
		}
	}
	return store.Project{}, fmt.Errorf("%w: unknown project %q (add it to config.toml)", ErrBadRequest, slug)
}

// freshID returns a ULID whose multiplexer name has never been used.
func (r *Registry) freshID(ctx context.Context, project string, now time.Time) (string, error) {
	for i := 0; i < 8; i++ {
		id := NewULID(now)
		if _, err := r.d.Store.FindByMuxSession(ctx, MuxName(project, id)); errors.Is(err, store.ErrNotFound) {
			return id, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("could not allocate a unique session id")
}

// Get resolves a full ULID or, for convenience in the CLI, a 6-char sid
// of a live session.
func (r *Registry) Get(ctx context.Context, ref string) (store.Session, error) {
	if len(ref) == 6 {
		live, err := r.d.Store.ListSessions(ctx, "", false)
		if err != nil {
			return store.Session{}, err
		}
		for _, x := range live {
			if SID6(x.ID) == strings.ToLower(ref) {
				return x, nil
			}
		}
		return store.Session{}, ErrNotFound
	}
	x, err := r.d.Store.GetSession(ctx, strings.ToUpper(ref))
	if errors.Is(err, store.ErrNotFound) {
		return x, ErrNotFound
	}
	return x, err
}

func (r *Registry) List(ctx context.Context, project string, includeEnded bool) ([]store.Session, error) {
	return r.d.Store.ListSessions(ctx, project, includeEnded)
}

func (r *Registry) Untracked() []Untracked {
	r.umu.Lock()
	defer r.umu.Unlock()
	return append([]Untracked(nil), r.untracked...)
}

// live returns a session that still has a pane.
func (r *Registry) live(ctx context.Context, ref string) (store.Session, error) {
	x, err := r.Get(ctx, ref)
	if err != nil {
		return x, err
	}
	if x.EndedAt != 0 || x.MuxPane == "" {
		return x, ErrSessionGone
	}
	return x, nil
}

// Kill ends the session's multiplexer session (DELETE /sessions/{s}).
func (r *Registry) Kill(ctx context.Context, ref string) (store.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.Get(ctx, ref)
	if err != nil || x.EndedAt != 0 {
		return x, err
	}
	if err := r.d.Mux.KillSession(ctx, x.MuxSession); err != nil && !errors.Is(err, mux.ErrNotFound) {
		return x, err
	}
	r.markEnded(&x)
	return x, r.d.Store.UpdateSession(ctx, x)
}

func (r *Registry) SetTitle(ctx context.Context, ref, title string) (store.Session, error) {
	x, err := r.Get(ctx, ref)
	if err != nil {
		return x, err
	}
	x.Title, x.UpdatedAt = title, r.d.Now().Unix()
	return x, r.d.Store.UpdateSession(ctx, x)
}

// Input types text literally, then presses Enter if submit.
func (r *Registry) Input(ctx context.Context, ref, text string, submit bool) error {
	x, err := r.live(ctx, ref)
	if err != nil {
		return err
	}
	if err := r.d.Mux.SendText(ctx, x.MuxSession, text); err != nil {
		return err
	}
	if submit {
		return r.d.Mux.SendKeys(ctx, x.MuxSession, "Enter")
	}
	return nil
}

// AllowedKeys are the key names POST /sessions/{s}/keys accepts.
var AllowedKeys = map[string]bool{
	"Enter": true, "Escape": true, "Tab": true, "BTab": true, "BSpace": true, "DC": true, "Space": true,
	"Up": true, "Down": true, "Left": true, "Right": true, "Home": true, "End": true, "PPage": true, "NPage": true,
	"C-c": true, "C-d": true, "C-z": true, "C-l": true, "C-r": true, "C-o": true, "C-t": true,
	"y": true, "n": true, "1": true, "2": true, "3": true,
}

func (r *Registry) Keys(ctx context.Context, ref string, keys []string) error {
	if len(keys) == 0 {
		return fmt.Errorf("%w: no keys", ErrBadRequest)
	}
	for _, k := range keys {
		if !AllowedKeys[k] {
			return fmt.Errorf("%w: key %q is not allowed", ErrBadRequest, k)
		}
	}
	x, err := r.live(ctx, ref)
	if err != nil {
		return err
	}
	return r.d.Mux.SendKeys(ctx, x.MuxSession, keys...)
}

func (r *Registry) Screen(ctx context.Context, ref string, lines int) (string, error) {
	x, err := r.live(ctx, ref)
	if err != nil {
		return "", err
	}
	return r.d.Mux.Capture(ctx, x.MuxSession, lines)
}

// AttachCommand returns the argv for a PTY client of a live session.
func (r *Registry) AttachCommand(ctx context.Context, ref string) (store.Session, []string, error) {
	x, err := r.live(ctx, ref)
	if err != nil {
		return x, nil, err
	}
	return x, r.d.Mux.AttachCommand(x.MuxSession), nil
}

func (r *Registry) markEnded(x *store.Session) {
	now := r.d.Now().Unix()
	x.State, x.EndedAt, x.UpdatedAt, x.MuxPane = StateEnded, now, now, ""
}
