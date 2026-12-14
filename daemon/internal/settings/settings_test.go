package settings

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func ptr[T any](v T) *T { return &v }

func TestDefaultsAndChanges(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m, err := New(ctx, st, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s := m.Get()
	if s.Notify.On || s.Notify.Details || s.Notify.URL != DefaultURL || s.Notify.IdleAfter != 3 || !s.Power.KeepAwake || s.Power.ReleaseAfter != 2 {
		t.Fatalf("nothing may be sent by default: %+v", s)
	}
	var p Patch
	p.Notify.On = ptr(true)
	s, err = m.Update(ctx, p)
	if err != nil || !regexp.MustCompile(`^tofu-[a-z0-9]{26}$`).MatchString(s.Notify.Topic) {
		t.Fatalf("%+v %v", s, err)
	}
	// The topic survives turning notifications off, and the daemon.
	p.Notify.On = ptr(false)
	m.Update(ctx, p)
	m, _ = New(ctx, st, &config.Config{})
	if g := m.Get(); g.Notify.On || g.Notify.Topic != s.Notify.Topic {
		t.Fatalf("%+v", g)
	}
	p = Patch{}
	p.Notify.Topic, p.Notify.URL = ptr(""), ptr(" https://ntfy.example.com/ ")
	if g, err := m.Update(ctx, p); err != nil || g.Notify.Topic == s.Notify.Topic || g.Notify.Topic == "" || g.Notify.URL != "https://ntfy.example.com" || m.Get() != g {
		t.Fatalf("%+v %v", g, err)
	}
	before := m.Get()
	for _, bad := range [][2]string{{"ftp://x", "t"}, {"https://u:p@x", "t"}, {"https://x/a", "t"}, {"nope", "t"}, {"https://x", "a/b"}, {"https://x", "a b"}} {
		p.Notify.URL, p.Notify.Topic = &bad[0], &bad[1]
		if _, err := m.Update(ctx, p); !errors.Is(err, errs.BadRequest) {
			t.Error(bad, err)
		}
	}
	if m.Get() != before {
		t.Fatal("a refused change must change nothing")
	}
}

func TestConfigGivesStartingValues(t *testing.T) {
	ctx := context.Background()
	st, _ := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	defer st.Close()
	c := &config.Config{
		Notify: config.Notify{URL: "https://push.example.com/", Topic: "mine", IdleAfter: ptr(0)},
		Power:  config.Power{KeepAwake: ptr(false)},
	}
	m, err := New(ctx, st, c)
	if err != nil {
		t.Fatal(err)
	}
	if s := m.Get(); !s.Notify.On || s.Notify.Topic != "mine" || s.Notify.URL != "https://push.example.com" || s.Notify.IdleAfter != 0 || s.Power.KeepAwake {
		t.Fatalf("%+v", s)
	}
	c.Notify.Topic = "a/b"
	if _, err := New(ctx, st, c); err == nil {
		t.Fatal("a bad topic in config.toml must be reported")
	}
}
