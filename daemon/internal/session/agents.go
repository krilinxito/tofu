package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// AddAgent starts an agent in a session, reopening the session if it ended.
func (r *Registry) AddAgent(ctx context.Context, sessionRef, kind string) (store.Agent, error) {
	if err := r.checkKind(kind); err != nil {
		return store.Agent{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.Agent{}, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return store.Agent{}, err
	}
	a, err := r.addAgentLocked(ctx, x, proj, kind)
	r.publish(ctx, EventUpdated, x.ID)
	return a, err
}

func (r *Registry) addAgentLocked(ctx context.Context, x store.Session, proj store.Project, kind string) (store.Agent, error) {
	now := r.d.Now()
	id, err := r.freshAgentID(ctx, proj.ID, now)
	if err != nil {
		return store.Agent{}, err
	}
	a := store.Agent{
		ID: id, SessionID: x.ID, Kind: kind, State: StateStarting,
		MuxSession: MuxName(proj.ID, id), MuxWindow: WindowName(kind, id), Cwd: proj.Root,
		CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}
	if err := r.d.Store.InsertAgent(ctx, a); err != nil {
		return a, err
	}
	pane, startErr := r.d.Mux.NewSession(ctx, mux.NewSessionOpts{
		Session: a.MuxSession, Window: a.MuxWindow, Cwd: proj.Root, Command: r.d.Commands[kind],
		Env: map[string]string{
			"TOFU_SESSION_ID": x.ID, "TOFU_AGENT_ID": id, "TOFU_DEVICE": r.d.Device,
			"TOFU_PROJECT": proj.ID, "TOFU_API": r.d.APIURL,
		},
	})
	if startErr != nil {
		a.State, a.EndedAt = StateError, now.Unix()
	} else {
		a.MuxPane = pane.PaneID
	}
	if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
		return a, err
	}
	if err := r.syncSessionLocked(ctx, x.ID); err != nil {
		return a, err
	}
	if startErr != nil {
		return a, fmt.Errorf("start %s in %s: %w", kind, r.d.Mux.Name(), startErr)
	}
	return a, nil
}

// freshAgentID returns a ULID whose multiplexer name has never been used.
func (r *Registry) freshAgentID(ctx context.Context, project string, now time.Time) (string, error) {
	for i := 0; i < 8; i++ {
		id := NewULID(now)
		if _, err := r.d.Store.FindAgentByMux(ctx, MuxName(project, id)); errors.Is(err, store.ErrNotFound) {
			return id, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("could not allocate a unique agent id")
}

// Agent resolves an agent of a session by full ULID or 6-char short id.
func (r *Registry) Agent(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.Agent{}, err
	}
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		return store.Agent{}, err
	}
	for _, a := range agents {
		if strings.EqualFold(a.ID, agentRef) || (len(agentRef) == 6 && Short(a.ID) == strings.ToLower(agentRef)) {
			return a, nil
		}
	}
	return store.Agent{}, fmt.Errorf("%w: agent %s in session %s", errs.NotFound, agentRef, sessionRef)
}

// liveAgent is Agent, but fails with Conflict if the agent has ended.
func (r *Registry) liveAgent(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, err
	}
	if a.EndedAt != 0 {
		return a, fmt.Errorf("%w: agent has ended", errs.Conflict)
	}
	return a, nil
}

// KillAgent ends one agent's multiplexer session.
func (r *Registry) KillAgent(ctx context.Context, sessionRef, agentRef string) (store.Agent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil || a.EndedAt != 0 {
		return a, err
	}
	if err := r.killAgentLocked(ctx, a); err != nil {
		return a, err
	}
	r.publish(ctx, EventUpdated, a.SessionID)
	return r.d.Store.GetAgent(ctx, a.ID)
}

func (r *Registry) killAgentLocked(ctx context.Context, a store.Agent) error {
	if err := r.d.Mux.KillSession(ctx, a.MuxSession); err != nil && !errors.Is(err, mux.ErrNotFound) {
		return err
	}
	if err := r.endAgent(ctx, &a); err != nil {
		return err
	}
	return r.syncSessionLocked(ctx, a.SessionID)
}

// endAgent records that an agent's process is gone, and its subagents with it.
func (r *Registry) endAgent(ctx context.Context, a *store.Agent) error {
	now := r.d.Now().Unix()
	a.State, a.EndedAt, a.UpdatedAt, a.MuxPane, a.Attention = StateEnded, now, now, "", false
	delete(r.tracks, a.ID)
	if err := r.d.Store.EndSubagents(ctx, a.ID, now); err != nil {
		return err
	}
	return r.d.Store.UpdateAgent(ctx, *a)
}

// Input types text literally, then presses Enter if submit.
func (r *Registry) Input(ctx context.Context, sessionRef, agentRef, text string, submit bool) error {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return err
	}
	if err := r.d.Mux.SendText(ctx, a.MuxSession, text); err != nil {
		return err
	}
	if submit {
		return r.d.Mux.SendKeys(ctx, a.MuxSession, "Enter")
	}
	return nil
}

// AllowedKeys are the key names the keys endpoint accepts.
var AllowedKeys = map[string]bool{
	"Enter": true, "Escape": true, "Tab": true, "BTab": true, "BSpace": true, "DC": true, "Space": true,
	"Up": true, "Down": true, "Left": true, "Right": true, "Home": true, "End": true, "PPage": true, "NPage": true,
	"C-c": true, "C-d": true, "C-z": true, "C-l": true, "C-r": true, "C-o": true, "C-t": true,
	"y": true, "n": true, "1": true, "2": true, "3": true,
}

func (r *Registry) Keys(ctx context.Context, sessionRef, agentRef string, keys []string) error {
	if len(keys) == 0 {
		return fmt.Errorf("%w: no keys", errs.BadRequest)
	}
	for _, k := range keys {
		if !AllowedKeys[k] {
			return fmt.Errorf("%w: key %q is not allowed", errs.BadRequest, k)
		}
	}
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return err
	}
	return r.d.Mux.SendKeys(ctx, a.MuxSession, keys...)
}

func (r *Registry) Screen(ctx context.Context, sessionRef, agentRef string, lines int) (string, error) {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return "", err
	}
	return r.d.Mux.Capture(ctx, a.MuxSession, lines)
}

// AttachCommand returns the argv for a PTY client of a live agent.
func (r *Registry) AttachCommand(ctx context.Context, sessionRef, agentRef string) (store.Agent, []string, error) {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return a, nil, err
	}
	return a, r.d.Mux.AttachCommand(a.MuxSession), nil
}
