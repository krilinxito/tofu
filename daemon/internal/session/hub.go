package session

import (
	"context"
	"log/slog"
	"sync"
)

// Event types on the /events stream (DESIGN §11.2).
const (
	EventSnapshot = "snapshot"
	EventCreated  = "session.created"
	EventUpdated  = "session.updated"
	EventEnded    = "session.ended"
	EventDeleted  = "session.deleted"
)

// Event tells clients what changed. Session events carry the whole session,
// so applying them in order always ends at the current state.
type Event struct {
	Type     string `json:"type"`
	Session  *View  `json:"session,omitempty"`
	ID       string `json:"id,omitempty"` // session.deleted
	Sessions []View `json:"sessions,omitempty"`
}

// hub fans events out. A subscriber that falls behind is dropped; its client
// reconnects and gets a fresh snapshot.
type hub struct {
	mu   sync.Mutex
	subs map[chan Event]bool
}

const hubBuffer = 64

func (h *hub) send(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- e:
		default:
			delete(h.subs, c)
			close(c)
		}
	}
}

func (h *hub) add() chan Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan Event]bool{}
	}
	c := make(chan Event, hubBuffer)
	h.subs[c] = true
	return c
}

func (h *hub) remove(c chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[c] {
		delete(h.subs, c)
		close(c)
	}
}

func (h *hub) empty() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) == 0
}

// Subscribe returns a full snapshot and the changes after it. The channel is
// closed if the subscriber can't keep up. Call cancel when done.
func (r *Registry) Subscribe(ctx context.Context) (snapshot Event, changes <-chan Event, cancel func(), err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	snapshot, err = r.snapshot(ctx)
	if err != nil {
		return snapshot, nil, nil, err
	}
	c := r.hub.add()
	return snapshot, c, func() { r.hub.remove(c) }, nil
}

func (r *Registry) snapshot(ctx context.Context) (Event, error) {
	vs, err := r.List(ctx, "", true)
	return Event{Type: EventSnapshot, Sessions: vs}, err
}

// publish sends a session's current state. It is called with r.mu held, so
// events go out in the order things happened.
func (r *Registry) publish(ctx context.Context, typ, sessionID string) {
	if r.hub.empty() {
		return
	}
	v, err := r.view(ctx, sessionID)
	if err != nil {
		slog.Warn("publish", "session", sessionID, "err", err)
		return
	}
	if v.EndedAt != 0 {
		typ = EventEnded
	}
	r.hub.send(Event{Type: typ, Session: &v})
}
