package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	// settle hides states that resolve themselves right away.
	settle = 3 * time.Second
	// spacing is the least time between two notifications of a session.
	spacing = 60 * time.Second
	// presence is how long after touching Tofu the user counts as there.
	presence = 60 * time.Second
	// retry is the wait after the server refused or couldn't be reached.
	retry = 30 * time.Second
)

// Deps configures a Watcher.
type Deps struct {
	Settings func() settings.Settings
	Sender   Sender
	Device   string
	// URL is where the phone opens Tofu; "" = notifications have no link.
	URL     string
	URLFunc func() string // optional live lookup (e.g. Tailscale URL once connected)
	// Phones are the Tofu apps that get notifications by push; Forget drops
	// one whose endpoint is gone. Both may be nil.
	Phones func() []Phone
	Forget func(endpoint string)
	Now    func() time.Time
}

// Watcher decides when the user should be told something. It looks at the
// live sessions every few seconds, so anything that ended in between (a
// permission answered at the desk) never reaches the phone.
type Watcher struct {
	d Deps

	mu      sync.Mutex
	present time.Time // last time the user did something in Tofu
	err     string

	started  bool
	agents   map[string]*agentMemory
	sessions map[string]*sessionMemory
	retryAt  time.Time
}

type agentMemory struct {
	event  event
	from   time.Time // when the event was first seen
	told   bool
	worked time.Duration // how long the current or last turn took
	turnAt time.Time     // when the turn started; zero = none running
}

type sessionMemory struct {
	last   time.Time // last notification
	shown  *Target   // where one is still on display, if so
	phones []Phone   // phones that still show one
}

// event is something worth telling, and what it is about. An agent can have
// several things to ask at once, such as two tasks to let through.
type event struct {
	kind string   // "" = nothing
	why  []string // each names one occurrence
}

// news reports whether e has something old hadn't. One question less isn't.
func (e event) news(old event) bool {
	if e.kind != old.kind {
		return true
	}
	return slices.ContainsFunc(e.why, func(w string) bool { return !slices.Contains(old.why, w) })
}

const (
	evNeeds  = "needs"
	evAuth   = "auth"
	evLimit  = "limit"
	evError  = "error"
	evDone   = "done"
	evBudget = "budget"
	evStuck  = "stuck"
)

func New(d Deps) *Watcher {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Watcher{d: d, agents: map[string]*agentMemory{}, sessions: map[string]*sessionMemory{}}
}

// Active records that the user is using Tofu on some device.
func (w *Watcher) Active() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.present = w.d.Now()
}

// Err is why the last notification couldn't be sent, "" if it was.
func (w *Watcher) Err() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (w *Watcher) setErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err = ""
	if err != nil {
		w.err = err.Error()
	}
}

// Present reports whether the user is using Tofu right now.
func (w *Watcher) Present() bool {
	now := w.d.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.present.IsZero() && now.Sub(w.present) < presence
}

// Test sends a notification now, so the user can check their phone.
// Sends to registered PWA/UnifiedPush phones and/or ntfy topic if enabled.
func (w *Watcher) Test(ctx context.Context) error {
	n := w.d.Settings().Notify
	var phones []Phone
	if w.d.Phones != nil {
		phones = w.d.Phones()
	}
	var firstErr error
	sent := false
	for _, p := range phones {
		if err := w.TestPhone(ctx, p); err != nil {
			if errors.Is(err, ErrGone) {
				w.forget(p)
			} else if firstErr == nil {
				firstErr = err
			}
		} else {
			sent = true
		}
	}
	if n.Topic != "" && (n.On || len(phones) == 0) {
		if err := w.d.Sender.Send(ctx, Target{n.URL, n.Topic}, Message{
			Title: "Tofu works here", Body: "You’ll hear from your agents like this.", Priority: PriorityHigh, Tag: "cat", Seq: "test",
		}); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		} else {
			sent = true
		}
	}
	if !sent && firstErr != nil {
		w.setErr(firstErr)
		return firstErr
	}
	w.setErr(firstErr)
	return firstErr
}

// Look compares the live sessions with what was known and sends what's due.
func (w *Watcher) Look(ctx context.Context, live []session.View) {
	now := w.d.Now()
	set := w.d.Settings().Notify
	var phones []Phone
	if w.d.Phones != nil {
		phones = w.d.Phones()
	}
	topic := set.On && set.Topic != ""
	on := topic || len(phones) > 0
	present := w.Present()
	agents, sessions := map[string]bool{}, map[string]bool{}
	for _, v := range live {
		sessions[v.ID] = true
		var ds []due
		open := false
		for _, a := range v.Agents {
			if a.EndedAt != 0 {
				continue
			}
			agents[a.ID] = true
			m := w.remember(v, a, now, time.Duration(set.IdleAfter)*time.Minute)
			if m.event.kind != "" {
				open = true
			}
			switch {
			case m.event.kind == "" || m.told:
			case !on || !w.started:
				// Nothing from before notifications were turned on.
				m.told = true
			case present:
				// They see errors as they happen. Questions and finished work
				// stay pending: the user may leave without noticing them.
				m.told = m.event.kind != evNeeds && m.event.kind != evDone
			case now.Sub(m.from) >= settle:
				ds = append(ds, due{a.Kind, m})
			}
		}
		// Factory Quiet Night (ADR 0031): suppress intermediate warnings/turns while
		// any agent is still working; only notify on terminal states (all idle/ended,
		// budget cap hit, auth required, or error).
		if v.Factory != nil && v.Factory.Enabled && v.Factory.QuietNight && len(ds) > 0 {
			anyWorking := false
			for _, a := range v.Agents {
				if a.EndedAt == 0 && (a.State == session.StateWorking || a.State == session.StateStarting) {
					anyWorking = true
					break
				}
			}
			filtered := ds[:0]
			for _, d := range ds {
				switch d.m.event.kind {
				case evBudget:
					d.m.told = true // suppress soft budget warnings at night
				case evLimit, evError, evAuth, evStuck:
					filtered = append(filtered, d)
				case evDone, evNeeds:
					if !anyWorking {
						filtered = append(filtered, d)
					}
					// While another agent is still working in Quiet Night, leave
					// d.m.told == false so pending questions/completions are still
					// delivered as soon as the squad settles instead of being dropped.
				}
			}
			ds = filtered
		}
		var to *Target
		if topic {
			to = &Target{set.URL, set.Topic}
		}
		w.deliver(ctx, v, ds, open, to, phones, set.Details, now)
	}
	for id := range w.agents {
		if !agents[id] {
			delete(w.agents, id)
		}
	}
	for id, m := range w.sessions {
		if !sessions[id] {
			w.clear(ctx, id, m)
			delete(w.sessions, id)
		}
	}
	w.started = true
}

// due is an event to tell now.
type due struct {
	agent string
	m     *agentMemory
}

// remember updates what is known about an agent.
func (w *Watcher) remember(v session.View, a store.Agent, now time.Time, idleAfter time.Duration) *agentMemory {
	m := w.agents[a.ID]
	if m == nil {
		m = &agentMemory{}
		w.agents[a.ID] = m
	}
	switch a.State {
	case session.StateWorking, session.StateNeedsInput:
		if m.turnAt.IsZero() {
			m.turnAt = now
			if !w.started {
				m.turnAt = time.Unix(a.UpdatedAt, 0) // it was already at it
			}
		}
	default:
		if !m.turnAt.IsZero() {
			m.worked, m.turnAt = now.Sub(m.turnAt), time.Time{}
		}
	}
	e := event{kind: kindOf(a)}
	if e.kind == evDone && m.worked < idleAfter {
		e.kind = ""
	}
	if e.kind != "" {
		e.why = reasons(v, a, e.kind)
	}
	if e.news(m.event) {
		m.from, m.told = now, false
	}
	m.event = e
	return m
}

// reasons names what an event is about. What waits for the user's approval
// goes by its own id: the agent that asked can go on working or finish its
// turn meanwhile, and that isn't a new question.
func reasons(v session.View, a store.Agent, kind string) []string {
	at := strconv.FormatInt(a.UpdatedAt, 10)
	if kind != evNeeds {
		return []string{at}
	}
	var why []string
	if a.State == session.StateNeedsInput {
		why = append(why, at)
	}
	for _, h := range v.Handoffs {
		if h.State == session.HandApproval && h.From == a.ID {
			why = append(why, h.ID)
		}
	}
	if v.TeamRequest != nil && v.TeamRequest.Agent == a.ID {
		why = append(why, v.TeamRequest.ID)
	}
	return why
}

func kindOf(a store.Agent) string {
	if a.Approvals > 0 { // its team waits for the user to let a handoff through
		return evNeeds
	}
	switch a.State {
	case session.StateNeedsInput:
		return evNeeds
	case session.StateAuthRequired:
		return evAuth
	case session.StateOverLimit:
		return evLimit
	case session.StateError:
		return evError
	case session.StateIdle:
		if a.Attention { // finished, and the user hasn't looked yet
			return evDone
		}
	}
	if a.QuietSince != 0 { // working, but nothing has moved for long
		return evStuck
	}
	if a.Alert != "" { // past a budget warning, and the user hasn't looked yet
		return evBudget
	}
	return ""
}

// deliver sends one notification for everything due in a session, or takes
// the last one away when nothing in it is waiting any more.
func (w *Watcher) deliver(ctx context.Context, v session.View, ds []due, open bool, to *Target, phones []Phone, details bool, now time.Time) {
	m := w.sessions[v.ID]
	if m == nil {
		m = &sessionMemory{}
		w.sessions[v.ID] = m
	}
	if !open {
		w.clear(ctx, v.ID, m)
		return
	}
	if len(ds) == 0 || (!m.last.IsZero() && now.Sub(m.last) < spacing) || now.Before(w.retryAt) {
		return
	}
	sent, failed := false, error(nil)
	if to != nil {
		if err := w.d.Sender.Send(ctx, *to, w.message(v, ds, details)); err != nil {
			failed = err
		} else {
			sent, m.shown = true, to
		}
	}
	if len(phones) > 0 {
		// Encrypted for the phone: it may say which session it is.
		msg := w.message(v, ds, true)
		for _, p := range phones {
			n := PushNote{Seq: msg.Seq, Kind: msg.Kind, Title: msg.Title, Body: msg.Body, Urgent: msg.Priority >= PriorityHigh, Device: p.Device, Session: v.ID}
			err := w.d.Sender.Push(ctx, p, n)
			switch {
			case err == nil:
				sent = true
				m.phones = addPhone(m.phones, p)
			case errors.Is(err, ErrGone):
				w.forget(p)
			case failed == nil:
				failed = err
			}
		}
	}
	w.setErr(failed)
	if failed != nil {
		slog.Warn("notification not sent", "err", failed)
	}
	if !sent {
		if failed != nil {
			w.retryAt = now.Add(retry)
		}
		return
	}
	for _, d := range ds {
		d.m.told = true
	}
	m.last = now
}

func addPhone(ps []Phone, p Phone) []Phone {
	for _, x := range ps {
		if x.Endpoint == p.Endpoint {
			return ps
		}
	}
	return append(ps, p)
}

func (w *Watcher) forget(p Phone) {
	slog.Info("a phone stopped getting notifications; forgotten")
	if w.d.Forget != nil {
		w.d.Forget(p.Endpoint)
	}
}

// TestPhone sends a notification to a phone that just registered.
func (w *Watcher) TestPhone(ctx context.Context, p Phone) error {
	return w.d.Sender.Push(ctx, p, PushNote{
		Seq: "test", Kind: "test", Title: "Tofu works here",
		Body: "You’ll hear from your agents like this.", Urgent: true, Device: p.Device,
	})
}

// isBrowserPushEndpoint reports whether endpoint belongs to a standard browser
// Web Push service enforcing userVisibleOnly:true (Chrome FCM, Apple APNs,
// Firefox Autopush, Edge WNS). Sending silent {clear:true} pushes to these
// causes Safari to revoke subscriptions after 3 pushes and Chrome to display
// forced background-update alerts.
func isBrowserPushEndpoint(endpoint string) bool {
	low := strings.ToLower(endpoint)
	return strings.Contains(low, "fcm.googleapis.com") ||
		strings.Contains(low, "web.push.apple.com") ||
		strings.Contains(low, "push.services.mozilla.com") ||
		strings.Contains(low, "notify.windows.com") ||
		strings.Contains(low, "wns.windows.com")
}

func (w *Watcher) clear(ctx context.Context, id string, m *sessionMemory) {
	// One try each: a notification left behind does no harm.
	if m.shown != nil {
		to := *m.shown
		m.shown = nil
		if err := w.d.Sender.Clear(ctx, to, seqOf(id)); err != nil {
			slog.Debug("notification not cleared", "err", err)
		}
	}
	phones := m.phones
	m.phones = nil
	for _, p := range phones {
		if isBrowserPushEndpoint(p.Endpoint) {
			continue
		}
		err := w.d.Sender.Push(ctx, p, PushNote{Seq: seqOf(id), Clear: true})
		if errors.Is(err, ErrGone) {
			w.forget(p)
		} else if err != nil {
			slog.Debug("notification not cleared", "err", err)
		}
	}
}

// seqOf names a session to the server without saying which one it is.
func seqOf(id string) string {
	h := sha256.Sum256([]byte("tofu notification " + id))
	return hex.EncodeToString(h[:8])
}

var names = map[string]string{"claude": "Claude Code", "agy": "Antigravity", "shell": "A shell"}

// says are the titles, most urgent first.
var says = []struct {
	kind, text, tag string
	priority        int
}{
	{evNeeds, " needs you", "raising_hand", PriorityHigh},
	{evAuth, " needs you to sign in", "key", PriorityHigh},
	{evLimit, " reached its budget", "hourglass", PriorityHigh},
	{evError, " stopped with an error", "warning", PriorityHigh},
	{evStuck, " may be stuck", "snail", PriorityHigh},
	{evBudget, " is past its budget warning", "hourglass_flowing_sand", PriorityDefault},
	{evDone, " finished", "white_check_mark", PriorityDefault},
}

// message never contains anything from the conversation: the server can read
// it. The session's name and link are there only if the user asked for them.
func (w *Watcher) message(v session.View, ds []due, details bool) Message {
	var lines []string
	out := Message{Seq: seqOf(v.ID)}
	for _, s := range says {
		for _, d := range ds {
			if d.m.event.kind != s.kind {
				continue
			}
			name := names[d.agent]
			if name == "" {
				name = "An agent"
			}
			if out.Title == "" {
				out.Title, out.Tag, out.Priority, out.Kind = name+s.text, s.tag, s.priority, s.kind
			} else {
				lines = append(lines, name+s.text)
			}
		}
	}
	if details {
		where := []string{v.ProjectID, w.d.Device}
		if v.Title != "" {
			where = append([]string{v.Title}, where...)
		}
		lines = append(lines, strings.Join(where, " · "))
		u := w.d.URL
		if u == "" && w.d.URLFunc != nil {
			u = w.d.URLFunc()
		}
		if u != "" {
			out.Click = u + "/#/s/" + strings.NewReplacer(":", "%3A", "/", "%2F").Replace(u) + "/" + v.ID
		}
	} else {
		lines = append(lines, "Open Tofu to see it.")
	}
	out.Body = strings.Join(lines, "\n")
	return out
}

// SendAlert pushes a one-shot notification (e.g. a failed 0-token script cron)
// using the user's configured ntfy / Web Push channels (ADR 0038).
func (w *Watcher) SendAlert(ctx context.Context, title, body string) {
	if w == nil || w.d.Settings == nil || w.d.Sender == nil {
		return
	}
	set := w.d.Settings().Notify
	msg := Message{Title: title, Body: body, Tag: "warning", Priority: PriorityHigh, Kind: evError}
	if set.On && set.Topic != "" {
		_ = w.d.Sender.Send(ctx, Target{URL: set.URL, Topic: set.Topic}, msg)
	}
	if w.d.Phones != nil {
		for _, p := range w.d.Phones() {
			if err := w.d.Sender.Push(ctx, p, PushNote{Title: title, Body: body, Kind: evError}); errors.Is(err, ErrGone) {
				w.forget(p)
			}
		}
	}
}
