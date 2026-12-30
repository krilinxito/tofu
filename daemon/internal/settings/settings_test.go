package settings

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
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
	if g, err := m.Update(ctx, p); err != nil || g.Notify.Topic == s.Notify.Topic || g.Notify.Topic == "" || g.Notify.URL != "https://ntfy.example.com" || !reflect.DeepEqual(m.Get(), g) {
		t.Fatalf("%+v %v", g, err)
	}
	before := m.Get()
	for _, bad := range [][2]string{{"ftp://x", "t"}, {"https://u:p@x", "t"}, {"https://x/a", "t"}, {"nope", "t"}, {"https://x", "a/b"}, {"https://x", "a b"}} {
		p.Notify.URL, p.Notify.Topic = &bad[0], &bad[1]
		if _, err := m.Update(ctx, p); !errors.Is(err, errs.BadRequest) {
			t.Error(bad, err)
		}
	}
	if !reflect.DeepEqual(m.Get(), before) {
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

func TestFallbackSettingsPersistenceAndValidation(t *testing.T) {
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
	def := m.Get().Fallback
	if def.Mode != FallbackModeBoth || !def.OnQuota || !def.OnError || def.MaxHops != 2 || len(def.Rules) != 0 {
		t.Fatalf("unexpected fallback defaults: %+v", def)
	}

	var p Patch
	rules := []FallbackRule{
		{
			FromKind:  "claude",
			FromModel: "opus",
			Chain:     []FallbackTarget{{Kind: "agy", Model: "gemini-4-carbon"}, {Kind: "codex"}},
		},
	}
	p.Fallback.Mode = ptr(FallbackModeFactory)
	p.Fallback.MaxHops = ptr(3)
	p.Fallback.Rules = &rules
	got, err := m.Update(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Fallback.Mode != FallbackModeFactory || got.Fallback.MaxHops != 3 || len(got.Fallback.Rules) != 1 || len(got.Fallback.Rules[0].Chain) != 2 {
		t.Fatalf("unexpected saved fallback: %+v", got.Fallback)
	}

	// Reload from SQLite and verify persistence.
	m2, err := New(ctx, st, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m2.Get().Fallback, got.Fallback) {
		t.Fatalf("fallback did not persist: %+v vs %+v", m2.Get().Fallback, got.Fallback)
	}

	// Invalid mode / empty chain / invalid agent kind must be refused.
	badMode := Patch{}
	badMode.Fallback.Mode = ptr("always")
	if _, err := m.Update(ctx, badMode); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("expected BadRequest for invalid mode, got %v", err)
	}
	badRule := Patch{}
	emptyChain := []FallbackRule{{FromKind: "claude", Chain: nil}}
	badRule.Fallback.Rules = &emptyChain
	if _, err := m.Update(ctx, badRule); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("expected BadRequest for empty chain, got %v", err)
	}
}

func TestRetentionAndAutoRemoteDispatchSettings(t *testing.T) {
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
	if s.SessionsRetentionDays != 180 || s.AttachmentsRetentionDays != 30 {
		t.Fatalf("unexpected retention defaults: sessions=%d attachments=%d", s.SessionsRetentionDays, s.AttachmentsRetentionDays)
	}
	if s.Teams.AutoRemoteDispatch {
		t.Fatalf("auto_remote_dispatch should default to false")
	}

	var p Patch
	p.SessionsRetentionDays = ptr(365)
	p.AttachmentsRetentionDays = ptr(14)
	p.Teams.AutoRemoteDispatch = ptr(true)
	got, err := m.Update(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionsRetentionDays != 365 || got.AttachmentsRetentionDays != 14 || !got.Teams.AutoRemoteDispatch {
		t.Fatalf("unexpected updated settings: %+v", got)
	}

	// Reload from SQLite.
	m2, err := New(ctx, st, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	got2 := m2.Get()
	if got2.SessionsRetentionDays != 365 || got2.AttachmentsRetentionDays != 14 || !got2.Teams.AutoRemoteDispatch {
		t.Fatalf("settings did not persist: %+v", got2)
	}

	// 0 = forever is valid; negative or >3650 is rejected.
	zero := Patch{SessionsRetentionDays: ptr(0), AttachmentsRetentionDays: ptr(0)}
	if g, err := m.Update(ctx, zero); err != nil || g.SessionsRetentionDays != 0 || g.AttachmentsRetentionDays != 0 {
		t.Fatalf("0 (forever) should be valid: %+v %v", g, err)
	}
	for _, bad := range []Patch{{SessionsRetentionDays: ptr(-1)}, {AttachmentsRetentionDays: ptr(-5)}, {SessionsRetentionDays: ptr(9999)}} {
		if _, err := m.Update(ctx, bad); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("expected BadRequest for %+v, got %v", bad, err)
		}
	}

	// Weekly default budget round-trip & validation.
	var wp Patch
	wp.Budget.WeekWarnPct = ptr(10.0)
	wp.Budget.WeekStopPct = ptr(25.0)
	wg, err := m.Update(ctx, wp)
	if err != nil || wg.Budget.WeekWarnPct != 10 || wg.Budget.WeekStopPct != 25 {
		t.Fatalf("weekly budget update: %+v %v", wg.Budget, err)
	}
	m3, err := New(ctx, st, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if got3 := m3.Get().Budget; got3.WeekWarnPct != 10 || got3.WeekStopPct != 25 {
		t.Fatalf("weekly budget did not persist: %+v", got3)
	}
	var badWeek Patch
	badWeek.Budget.WeekStopPct = ptr(-2.0)
	if _, err := m.Update(ctx, badWeek); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("expected BadRequest for negative week_stop_pct, got %v", err)
	}
}
