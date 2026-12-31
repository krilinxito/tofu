package notify

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

type fakeSender struct {
	sent     []Message
	to       []Target
	cleared  []string
	fail     error
	pushed   []PushNote
	pushFail error
}

func (f *fakeSender) Send(_ context.Context, to Target, m Message) error {
	if f.fail != nil {
		return f.fail
	}
	f.sent, f.to = append(f.sent, m), append(f.to, to)
	return nil
}

func (f *fakeSender) Clear(_ context.Context, _ Target, seq string) error {
	f.cleared = append(f.cleared, seq)
	return nil
}

func (f *fakeSender) Push(_ context.Context, p Phone, n PushNote) error {
	if f.pushFail != nil {
		return f.pushFail
	}
	f.pushed = append(f.pushed, n)
	return nil
}

// world is a watcher over sessions the test moves by hand.
type world struct {
	t    *testing.T
	w    *Watcher
	f    *fakeSender
	now  time.Time
	set  settings.Settings
	live []session.View
}

func newWorld(t *testing.T, agents ...string) *world {
	x := &world{t: t, f: &fakeSender{}, now: time.Unix(1797200000, 0)}
	x.set.Notify = settings.Notify{On: true, URL: "https://ntfy.test", Topic: "t", IdleAfter: 3}
	x.w = New(Deps{Settings: func() settings.Settings { return x.set }, Sender: x.f, Device: "pc",
		URL: "https://pc.tail.ts.net", Now: func() time.Time { return x.now }})
	v := session.View{Session: store.Session{ID: "S1", ProjectID: "shop", Title: "Fix login"}}
	for i, k := range agents {
		v.Agents = append(v.Agents, store.Agent{ID: string(rune('a' + i)), Kind: k, State: session.StateIdle, UpdatedAt: x.now.Unix()})
	}
	x.live = []session.View{v}
	x.pass(2 * time.Second)
	return x
}

func (x *world) state(i int, s string) {
	a := &x.live[0].Agents[i]
	a.State, a.UpdatedAt, a.Attention = s, x.now.Unix(), false
}

// pass lets time go by, looking every two seconds as the daemon does.
func (x *world) pass(d time.Duration) {
	for end := x.now.Add(d); x.now.Before(end); x.now = x.now.Add(2 * time.Second) {
		x.w.Look(context.Background(), x.live)
	}
}

func (x *world) want(titles ...string) {
	x.t.Helper()
	var got []string
	for _, m := range x.f.sent {
		got = append(got, m.Title)
	}
	if strings.Join(got, "|") != strings.Join(titles, "|") {
		x.t.Fatalf("sent %q, want %q", got, titles)
	}
}

func TestNeedsInputIsToldOnceAndCleared(t *testing.T) {
	x := newWorld(t, "claude")
	x.state(0, session.StateWorking)
	x.pass(10 * time.Second)
	x.state(0, session.StateNeedsInput)
	x.pass(2 * time.Second)
	x.want() // it may resolve itself
	x.pass(10 * time.Minute)
	x.want("Claude Code needs you")
	if m := x.f.sent[0]; m.Priority != PriorityHigh || m.Click != "" || strings.Contains(m.Body+m.Title, "Fix login") || m.Body == "" || strings.Contains(m.Seq, "S1") {
		t.Fatalf("names must not be sent unless asked: %+v", m)
	}
	if len(x.f.cleared) != 0 {
		t.Fatal("still waiting")
	}
	x.state(0, session.StateWorking)
	x.pass(10 * time.Second)
	if len(x.f.cleared) != 1 || x.f.cleared[0] != x.f.sent[0].Seq {
		t.Fatal("an answered question leaves the phone", x.f.cleared)
	}
}

func TestAnsweredRightAwayIsNotTold(t *testing.T) {
	x := newWorld(t, "claude")
	x.state(0, session.StateNeedsInput)
	x.pass(2 * time.Second)
	x.state(0, session.StateWorking)
	x.pass(time.Minute)
	x.want()
}

func TestNextQuestionWaitsItsTurn(t *testing.T) {
	x := newWorld(t, "claude")
	x.state(0, session.StateNeedsInput)
	x.pass(6 * time.Second)
	x.state(0, session.StateWorking)
	x.pass(4 * time.Second)
	x.state(0, session.StateNeedsInput)
	x.pass(30 * time.Second)
	x.want("Claude Code needs you")
	x.pass(40 * time.Second)
	x.want("Claude Code needs you", "Claude Code needs you")
}

func TestFinished(t *testing.T) {
	x := newWorld(t, "agy")
	done := func(worked time.Duration) {
		x.state(0, session.StateWorking)
		x.pass(worked)
		x.state(0, session.StateIdle)
		x.live[0].Agents[0].Attention = true
		x.pass(10 * time.Second)
	}
	done(2 * time.Minute)
	x.want() // short turns aren't worth a buzz
	done(4 * time.Minute)
	x.want("Antigravity finished")
	if x.f.sent[0].Priority != PriorityDefault {
		t.Fatal("finishing isn't urgent")
	}
	// Seen in Tofu: gone from the phone.
	x.live[0].Agents[0].Attention = false
	x.pass(4 * time.Second)
	if len(x.f.cleared) != 1 {
		t.Fatal(x.f.cleared)
	}
}

func TestQuestionsDoNotCutATurnShort(t *testing.T) {
	x := newWorld(t, "claude")
	x.state(0, session.StateWorking)
	x.pass(2 * time.Minute)
	x.state(0, session.StateNeedsInput)
	x.pass(2 * time.Second)
	x.state(0, session.StateWorking)
	x.pass(90 * time.Second)
	x.state(0, session.StateIdle)
	x.live[0].Agents[0].Attention = true
	x.pass(10 * time.Second)
	x.want("Claude Code finished")
}

func TestQuietWhileTheUserIsThere(t *testing.T) {
	x := newWorld(t, "claude", "agy")
	x.w.Active()
	x.state(0, session.StateNeedsInput)
	x.state(1, session.StateError)
	x.pass(50 * time.Second)
	x.want()
	x.pass(20 * time.Second) // they left without answering; the error they saw
	x.want("Claude Code needs you")
}

func TestOneNotificationPerSession(t *testing.T) {
	x := newWorld(t, "claude", "agy", "claude")
	x.set.Notify.Details = true
	x.state(0, session.StateError)
	x.state(1, session.StateNeedsInput)
	x.pass(10 * time.Second)
	x.want("Antigravity needs you")
	m := x.f.sent[0]
	if m.Body != "Claude Code stopped with an error\nFix login · shop · pc" || m.Click != "https://pc.tail.ts.net/#/s/https%3A%2F%2Fpc.tail.ts.net/S1" {
		t.Fatalf("%+v", m)
	}
}

func TestOffOrOldMeansSilent(t *testing.T) {
	x := newWorld(t, "claude")
	x.set.Notify.On = false
	x.state(0, session.StateNeedsInput)
	x.pass(time.Minute)
	x.set.Notify.On = true // what was already waiting isn't news
	x.pass(time.Minute)
	x.want()

	// The same for a daemon that starts with an agent waiting.
	w2 := New(x.w.d)
	x.w = w2
	x.pass(time.Minute)
	x.want()
}

func TestRetriesWhenTheServerFails(t *testing.T) {
	x := newWorld(t, "claude")
	x.f.fail = errors.New("down")
	x.state(0, session.StateNeedsInput)
	x.pass(20 * time.Second)
	if x.w.Err() != "down" {
		t.Fatal(x.w.Err())
	}
	x.f.fail = nil
	x.pass(40 * time.Second)
	x.want("Claude Code needs you")
	if x.w.Err() != "" {
		t.Fatal(x.w.Err())
	}
	// Ending the session takes it off the phone too.
	x.live = nil
	x.pass(2 * time.Second)
	if len(x.f.cleared) != 1 || len(x.w.agents) != 0 || len(x.w.sessions) != 0 {
		t.Fatalf("%+v", x.f.cleared)
	}
}

func TestPhones(t *testing.T) {
	x := newWorld(t, "claude")
	x.set.Notify.On = false // only the phone
	phone := Phone{Endpoint: "https://ntfy.test/upX?up=1", Device: "https://pc.tail.ts.net"}
	var forgot []string
	x.w.d.Phones = func() []Phone {
		if len(forgot) > 0 {
			return nil
		}
		return []Phone{phone}
	}
	x.w.d.Forget = func(e string) { forgot = append(forgot, e) }
	x.state(0, session.StateNeedsInput)
	x.pass(10 * time.Second)
	if len(x.f.sent) != 0 || len(x.f.pushed) != 1 {
		t.Fatalf("ntfy %v, phone %v", x.f.sent, x.f.pushed)
	}
	n := x.f.pushed[0]
	// Encrypted for the phone, so it names the session and how to open it.
	if n.Title != "Claude Code needs you" || !n.Urgent || n.Session != "S1" || n.Kind != "needs" || n.Device != phone.Device || !strings.Contains(n.Body, "Fix login") {
		t.Fatalf("note %+v", n)
	}
	x.state(0, session.StateWorking)
	x.pass(4 * time.Second)
	if c := x.f.pushed[len(x.f.pushed)-1]; !c.Clear || c.Seq != n.Seq {
		t.Fatalf("not cleared: %+v", x.f.pushed)
	}
	// A phone that went away is forgotten.
	x.f.pushFail = ErrGone
	x.pass(2 * time.Minute)
	x.state(0, session.StateNeedsInput)
	x.pass(10 * time.Second)
	if len(forgot) != 1 || forgot[0] != phone.Endpoint || x.w.Err() != "" {
		t.Fatalf("forgot %v, err %q", forgot, x.w.Err())
	}
}

func TestBrowserPushSkipsSilentClear(t *testing.T) {
	x := newWorld(t, "claude")
	x.set.Notify.On = false
	browserPhone := Phone{
		Endpoint: "https://web.push.apple.com/QHxyz123",
		Device:   "https://pc.tail.ts.net",
	}
	x.w.d.Phones = func() []Phone { return []Phone{browserPhone} }
	x.state(0, session.StateNeedsInput)
	x.pass(10 * time.Second)
	if len(x.f.pushed) != 1 || x.f.pushed[0].Clear {
		t.Fatalf("expected 1 real push, got %+v", x.f.pushed)
	}
	// Answering must NOT send a silent {Clear: true} push to Apple/Chrome/Firefox endpoints.
	x.state(0, session.StateWorking)
	x.pass(6 * time.Second)
	if len(x.f.pushed) != 1 {
		t.Fatalf("browser push endpoint should not receive silent clear push: %+v", x.f.pushed)
	}
}

func TestQuietNightDeliversPendingOnceIdle(t *testing.T) {
	x := newWorld(t, "claude", "agy")
	x.live[0].Factory = &store.FactoryConfig{Enabled: true, QuietNight: true}
	// Both start working; agent 0 asks for input while agent 1 keeps working.
	x.state(0, session.StateWorking)
	x.state(1, session.StateWorking)
	x.pass(10 * time.Second)
	x.state(0, session.StateNeedsInput)
	x.pass(30 * time.Second)
	// Still quiet because agent 1 is working.
	x.want()
	// Now agent 1 finishes (becomes idle), while agent 0 still needs input.
	x.state(1, session.StateIdle)
	x.pass(10 * time.Second)
	// The pending needs-input alert MUST now be delivered (not dropped).
	x.want("Claude Code needs you")
}

func TestManualTestNotifiesPhonesWithoutNtfy(t *testing.T) {
	x := newWorld(t, "claude")
	x.set.Notify.On = false
	x.set.Notify.Topic = ""
	phone := Phone{
		Endpoint: "https://fcm.googleapis.com/fcm/send/abc",
		Device:   "https://pc.tail.ts.net",
	}
	x.w.d.Phones = func() []Phone { return []Phone{phone} }
	if err := x.w.Test(context.Background()); err != nil {
		t.Fatalf("Test with registered phone should succeed without ntfy: %v", err)
	}
	if len(x.f.pushed) != 1 || x.f.pushed[0].Device != phone.Device || x.f.pushed[0].Kind != "test" {
		t.Fatalf("unexpected test push: %+v", x.f.pushed)
	}
}

// One task to approve is told once, whatever the agent that asked does next.
func TestApprovalIsToldOnce(t *testing.T) {
	x := newWorld(t, "claude")
	ask := func(ids ...string) {
		x.live[0].Handoffs = nil
		for _, id := range ids {
			x.live[0].Handoffs = append(x.live[0].Handoffs, session.Handoff{ID: id, From: "a", State: session.HandApproval})
		}
		x.live[0].Agents[0].Approvals = len(ids)
	}
	x.state(0, session.StateWorking)
	ask("h1")
	x.pass(10 * time.Second)
	x.want("Claude Code needs you")
	x.state(0, session.StateIdle) // it asked and ended its turn
	x.pass(2 * time.Minute)
	x.state(0, session.StateWorking)
	x.pass(2 * time.Minute)
	x.want("Claude Code needs you")
	// A second task is news; answering one of the two isn't.
	ask("h1", "h2")
	x.pass(10 * time.Second)
	x.want("Claude Code needs you", "Claude Code needs you")
	ask("h2")
	x.pass(2 * time.Minute)
	x.want("Claude Code needs you", "Claude Code needs you")
	ask()
	x.pass(4 * time.Second)
	if len(x.f.cleared) != 1 {
		t.Fatal(x.f.cleared)
	}
}

// A browser that subscribes again replaces its old address.
func TestBookKeepsOneAddressPerDevice(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	b, err := NewBook(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ at, paired string }{{"1", "phone"}, {"2", "phone"}, {"3", "laptop"}, {"4", ""}, {"5", ""}} {
		ph := Phone{Endpoint: "https://push.test/" + p.at, Paired: p.paired, Auth: "BTBZMqHH6r4Tts7J_aSIgg",
			Key: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"}
		if _, err := b.Add(context.Background(), ph); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, p := range b.List() {
		got = append(got, p.Endpoint[len(p.Endpoint)-1:])
	}
	slices.Sort(got)
	if strings.Join(got, "") != "2345" {
		t.Fatal(got)
	}
}

func TestStuckIsTold(t *testing.T) {
	x := newWorld(t, "claude")
	x.live[0].Factory = &store.FactoryConfig{Enabled: true, QuietNight: true}
	x.state(0, session.StateWorking)
	x.pass(10 * time.Second)
	x.want()
	x.live[0].Agents[0].QuietSince = x.now.Unix() // also at night: nobody else will notice
	x.pass(20 * time.Second)
	x.want("Claude Code may be stuck")
}
