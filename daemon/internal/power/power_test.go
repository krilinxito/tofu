package power

import (
	"errors"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

type fake struct {
	held bool
	fail error
}

func (f *fake) Hold() error {
	if f.fail == nil {
		f.held = true
	}
	return f.fail
}
func (f *fake) Release() error { f.held = false; return nil }

func TestKeeper(t *testing.T) {
	now := time.Unix(1797200000, 0)
	set := settings.Settings{Power: settings.Power{KeepAwake: true, ReleaseAfter: 2}}
	f := &fake{}
	k := NewKeeper(f, func() settings.Settings { return set }, func() time.Time { return now })
	look := func(state string, ended int64) {
		k.Look([]session.View{{Agents: []store.Agent{{State: state, EndedAt: ended}}}})
	}
	step := func(name string, want bool) {
		t.Helper()
		if on, _ := k.Awake(); on != want || f.held != want {
			t.Fatalf("%s: awake %v, held %v", name, on, f.held)
		}
	}
	look(session.StateIdle, 0)
	step("idle", false)
	look(session.StateWorking, 1)
	step("ended", false)
	look(session.StateWorking, 0)
	step("working", true)
	look(session.StateNeedsInput, 0)
	now = now.Add(119 * time.Second)
	look(session.StateIdle, 0)
	step("just finished", true)
	now = now.Add(2 * time.Second)
	look(session.StateIdle, 0)
	step("2 minutes later", false)

	look(session.StateNeedsInput, 0)
	step("waiting for an answer", true)
	set.Power.KeepAwake = false
	look(session.StateWorking, 0)
	step("turned off", false)

	set.Power.KeepAwake = true
	f.fail = errors.New("refused")
	look(session.StateWorking, 0)
	if on, err := k.Awake(); on || err != "refused" {
		t.Fatal(on, err)
	}
	f.fail = nil
	now = now.Add(61 * time.Second)
	look(session.StateWorking, 0)
	step("retried", true)
	k.Stop()
	step("daemon stopping", false)
}
