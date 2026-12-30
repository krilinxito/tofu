// Package settings holds what the user can change while the daemon runs
// (ADR 0009). config.toml gives the starting values and is never written;
// changes made in the app are kept in the database and win.
package settings

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/errs"
)

type Settings struct {
	Notify                   Notify          `json:"notify"`
	Power                    Power           `json:"power"`
	Budget                   Budget          `json:"budget"`
	Teams                    Teams           `json:"teams"`
	Fallback                 Fallback        `json:"fallback"`
	Runtime                  RuntimeSettings `json:"runtime"`
	AutoTrustProjects        bool            `json:"auto_trust_projects"`
	SessionsRetentionDays    int             `json:"sessions_retention_days"`
	AttachmentsRetentionDays int             `json:"attachments_retention_days"`
}

// RuntimeSettings selects whether each non-Claude agent runs via structured
// ACP ("acp", default) or interactive terminal multiplexer ("pty") (ADR 0037).
// Claude Code always runs in psmux/tmux PTY.
type RuntimeSettings struct {
	Agy      string `json:"agy"`
	OpenCode string `json:"opencode"`
	Codex    string `json:"codex"`
}

const (
	RuntimeACP = "acp"
	RuntimePTY = "pty"
)

// ForKind returns the configured runtime ("acp" or "pty") for an agent kind.
func (r RuntimeSettings) ForKind(kind string) string {
	switch kind {
	case "agy":
		if r.Agy == RuntimePTY {
			return RuntimePTY
		}
		return RuntimeACP
	case "opencode":
		if r.OpenCode == RuntimePTY {
			return RuntimePTY
		}
		return RuntimeACP
	case "codex":
		if r.Codex == RuntimePTY {
			return RuntimePTY
		}
		return RuntimeACP
	default:
		return RuntimePTY
	}
}

const (
	FallbackModeOff     = "off"
	FallbackModeFactory = "factory"
	FallbackModeBoth    = "both"
)

// FallbackTarget is one candidate replacement agent in a fallback chain (ADR 0035).
type FallbackTarget struct {
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Mode   string `json:"mode,omitempty"`
}

// FallbackRule maps a failing or capped agent (by kind + optional model match)
// to an ordered chain of replacements. The first installed candidate with free
// 5h quota takes over.
type FallbackRule struct {
	FromKind  string           `json:"from_kind"`
	FromModel string           `json:"from_model,omitempty"`
	Chain     []FallbackTarget `json:"chain"`
}

// Fallback configures automatic and manual agent relay when an agent hits its
// 5h quota cap, stops with an error, or crashes mid-task (ADR 0035).
type Fallback struct {
	Mode    string         `json:"mode"`     // "off" | "factory" | "both"
	OnQuota bool           `json:"on_quota"` // relay on 5h Sleep Safe / budget stop
	OnError bool           `json:"on_error"` // relay on fatal CLI error or unexpected crash
	MaxHops int            `json:"max_hops"` // max consecutive auto-relays per lineage (1..4)
	Rules   []FallbackRule `json:"rules"`
}

// Teams configures skill-activated temporary teams (ADR 0029) and opt-in
// client-side automatic remote fleet dispatch over Tailscale (ADR 0039).
type Teams struct {
	AutoStart          bool `json:"auto_start"`
	AutoRemoteDispatch bool `json:"auto_remote_dispatch"`
}

// Budget is every agent's budget unless it has its own, in percent of the
// 5-hour and weekly subscription windows; 0 = none.
type Budget struct {
	WarnPct     float64 `json:"warn_pct"`
	StopPct     float64 `json:"stop_pct"`
	SubWarnPct  float64 `json:"sub_warn_pct"`
	WeekWarnPct float64 `json:"week_warn_pct"`
	WeekStopPct float64 `json:"week_stop_pct"`
	// AccountWeekStopPct is about the whole account's week (ADR 0048).
	AccountWeekStopPct float64 `json:"account_week_stop_pct"`
}

type Notify struct {
	On  bool   `json:"on"`
	URL string `json:"url"`
	// Topic works like a password: whoever knows it can read what is sent.
	Topic string `json:"topic"`
	// Details adds the session's name, project, device and link.
	Details   bool `json:"details"`
	IdleAfter int  `json:"idle_after_minutes"`
}

type Power struct {
	KeepAwake    bool `json:"keep_awake"`
	ReleaseAfter int  `json:"release_after_minutes"`
}

// Patch is a change; nil fields stay as they are.
type Patch struct {
	Notify struct {
		On      *bool   `json:"on,omitempty"`
		URL     *string `json:"url,omitempty"`
		Topic   *string `json:"topic,omitempty"` // "" = make a new one
		Details *bool   `json:"details,omitempty"`
	} `json:"notify"`
	Power struct {
		KeepAwake *bool `json:"keep_awake,omitempty"`
	} `json:"power"`
	Budget struct {
		WarnPct     *float64 `json:"warn_pct,omitempty"`
		StopPct     *float64 `json:"stop_pct,omitempty"`
		SubWarnPct  *float64 `json:"sub_warn_pct,omitempty"`
		WeekWarnPct *float64 `json:"week_warn_pct,omitempty"`
		WeekStopPct *float64 `json:"week_stop_pct,omitempty"`

		AccountWeekStopPct *float64 `json:"account_week_stop_pct,omitempty"`
	} `json:"budget"`
	Teams struct {
		AutoStart          *bool `json:"auto_start,omitempty"`
		AutoRemoteDispatch *bool `json:"auto_remote_dispatch,omitempty"`
	} `json:"teams"`
	Fallback struct {
		Mode    *string         `json:"mode,omitempty"`
		OnQuota *bool           `json:"on_quota,omitempty"`
		OnError *bool           `json:"on_error,omitempty"`
		MaxHops *int            `json:"max_hops,omitempty"`
		Rules   *[]FallbackRule `json:"rules,omitempty"`
	} `json:"fallback"`
	Runtime struct {
		Agy      *string `json:"agy,omitempty"`
		OpenCode *string `json:"opencode,omitempty"`
		Codex    *string `json:"codex,omitempty"`
	} `json:"runtime"`
	AutoTrustProjects        *bool `json:"auto_trust_projects,omitempty"`
	SessionsRetentionDays    *int  `json:"sessions_retention_days,omitempty"`
	AttachmentsRetentionDays *int  `json:"attachments_retention_days,omitempty"`
}

const (
	DefaultURL = "https://ntfy.sh"
	key        = "app" // in the settings table
)

type keyValue interface {
	Setting(ctx context.Context, key string) (string, error)
	PutSetting(ctx context.Context, key, value string) error
}

type Manager struct {
	st  keyValue
	def Settings

	mu      sync.Mutex
	changed Patch // everything the user changed in the app
}

func defaults(c *config.Config) Settings {
	s := Settings{
		Notify: Notify{On: c.Notify.Topic != "", URL: DefaultURL, Topic: c.Notify.Topic, IdleAfter: 3},
		Power:  Power{KeepAwake: true, ReleaseAfter: 2},
		Budget: Budget{WarnPct: 15, StopPct: 30, SubWarnPct: 5},
		Fallback: Fallback{
			Mode:    FallbackModeBoth,
			OnQuota: true,
			OnError: true,
			MaxHops: 2,
			Rules:   []FallbackRule{},
		},
		Runtime: RuntimeSettings{
			Agy:      RuntimeACP,
			OpenCode: RuntimeACP,
			Codex:    RuntimeACP,
		},
		AutoTrustProjects:        true,
		SessionsRetentionDays:    c.Retention(),
		AttachmentsRetentionDays: c.AttachmentsRetention(),
	}
	apply(&s.Budget.WarnPct, c.Budget.WarnPct)
	apply(&s.Budget.StopPct, c.Budget.StopPct)
	apply(&s.Budget.SubWarnPct, c.Budget.SubWarnPct)
	apply(&s.Budget.WeekWarnPct, c.Budget.WeekWarnPct)
	apply(&s.Budget.WeekStopPct, c.Budget.WeekStopPct)
	apply(&s.Budget.AccountWeekStopPct, c.Budget.AccountWeekStopPct)
	if c.Notify.URL != "" {
		s.Notify.URL = c.Notify.URL
	}
	if c.Notify.IdleAfter != nil {
		s.Notify.IdleAfter = *c.Notify.IdleAfter
	}
	if c.Power.KeepAwake != nil {
		s.Power.KeepAwake = *c.Power.KeepAwake
	}
	if c.Power.ReleaseAfter != nil {
		s.Power.ReleaseAfter = *c.Power.ReleaseAfter
	}
	return s
}

func New(ctx context.Context, st keyValue, c *config.Config) (*Manager, error) {
	m := &Manager{st: st, def: defaults(c)}
	v, err := st.Setting(ctx, key)
	if err != nil {
		return nil, err
	}
	if v != "" {
		if err := json.Unmarshal([]byte(v), &m.changed); err != nil {
			return nil, fmt.Errorf("stored settings: %w", err)
		}
	}
	s, err := m.clean(m.changed.over(m.def))
	if err != nil {
		return nil, fmt.Errorf("config.toml: %w", err)
	}
	// Cleaned once here, so Get can't fail later.
	if m.changed.Notify.URL == nil {
		m.def.Notify.URL = s.Notify.URL
	}
	return m, nil
}

// over applies the patch to s.
func (p Patch) over(s Settings) Settings {
	apply(&s.Notify.On, p.Notify.On)
	apply(&s.Notify.URL, p.Notify.URL)
	apply(&s.Notify.Topic, p.Notify.Topic)
	apply(&s.Notify.Details, p.Notify.Details)
	apply(&s.Power.KeepAwake, p.Power.KeepAwake)
	apply(&s.Budget.WarnPct, p.Budget.WarnPct)
	apply(&s.Budget.StopPct, p.Budget.StopPct)
	apply(&s.Budget.SubWarnPct, p.Budget.SubWarnPct)
	apply(&s.Budget.WeekWarnPct, p.Budget.WeekWarnPct)
	apply(&s.Budget.WeekStopPct, p.Budget.WeekStopPct)
	apply(&s.Budget.AccountWeekStopPct, p.Budget.AccountWeekStopPct)
	apply(&s.Teams.AutoStart, p.Teams.AutoStart)
	apply(&s.Teams.AutoRemoteDispatch, p.Teams.AutoRemoteDispatch)
	apply(&s.Fallback.Mode, p.Fallback.Mode)
	apply(&s.Fallback.OnQuota, p.Fallback.OnQuota)
	apply(&s.Fallback.OnError, p.Fallback.OnError)
	apply(&s.Fallback.MaxHops, p.Fallback.MaxHops)
	apply(&s.Runtime.Agy, p.Runtime.Agy)
	apply(&s.Runtime.OpenCode, p.Runtime.OpenCode)
	apply(&s.Runtime.Codex, p.Runtime.Codex)
	apply(&s.AutoTrustProjects, p.AutoTrustProjects)
	apply(&s.SessionsRetentionDays, p.SessionsRetentionDays)
	apply(&s.AttachmentsRetentionDays, p.AttachmentsRetentionDays)
	if p.Fallback.Rules != nil {
		s.Fallback.Rules = cloneRules(*p.Fallback.Rules)
	} else {
		s.Fallback.Rules = cloneRules(s.Fallback.Rules)
	}
	return s
}

func cloneRules(in []FallbackRule) []FallbackRule {
	out := make([]FallbackRule, len(in))
	for i, r := range in {
		out[i] = FallbackRule{
			FromKind:  r.FromKind,
			FromModel: r.FromModel,
			Chain:     append([]FallbackTarget(nil), r.Chain...),
		}
	}
	return out
}

func apply[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

func (m *Manager) Get() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.changed.over(m.def)
}

// Update applies a change and stores it.
func (m *Manager) Update(ctx context.Context, p Patch) (Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.changed
	keep(&next.Notify.On, p.Notify.On)
	keep(&next.Notify.URL, p.Notify.URL)
	keep(&next.Notify.Topic, p.Notify.Topic)
	keep(&next.Notify.Details, p.Notify.Details)
	keep(&next.Power.KeepAwake, p.Power.KeepAwake)
	keep(&next.Budget.WarnPct, p.Budget.WarnPct)
	keep(&next.Budget.StopPct, p.Budget.StopPct)
	keep(&next.Budget.SubWarnPct, p.Budget.SubWarnPct)
	keep(&next.Budget.WeekWarnPct, p.Budget.WeekWarnPct)
	keep(&next.Budget.WeekStopPct, p.Budget.WeekStopPct)
	keep(&next.Budget.AccountWeekStopPct, p.Budget.AccountWeekStopPct)
	keep(&next.Teams.AutoStart, p.Teams.AutoStart)
	keep(&next.Teams.AutoRemoteDispatch, p.Teams.AutoRemoteDispatch)
	keep(&next.Fallback.Mode, p.Fallback.Mode)
	keep(&next.Fallback.OnQuota, p.Fallback.OnQuota)
	keep(&next.Fallback.OnError, p.Fallback.OnError)
	keep(&next.Fallback.MaxHops, p.Fallback.MaxHops)
	keep(&next.Runtime.Agy, p.Runtime.Agy)
	keep(&next.Runtime.OpenCode, p.Runtime.OpenCode)
	keep(&next.Runtime.Codex, p.Runtime.Codex)
	keep(&next.AutoTrustProjects, p.AutoTrustProjects)
	keep(&next.SessionsRetentionDays, p.SessionsRetentionDays)
	keep(&next.AttachmentsRetentionDays, p.AttachmentsRetentionDays)
	if p.Fallback.Rules != nil {
		cp := cloneRules(*p.Fallback.Rules)
		next.Fallback.Rules = &cp
	}
	s := next.over(m.def)
	if s.Notify.Topic == "" && (s.Notify.On || p.Notify.Topic != nil) {
		t := newTopic()
		next.Notify.Topic, s.Notify.Topic = &t, t
	}
	s, err := m.clean(s)
	if err != nil {
		return Settings{}, fmt.Errorf("%w: %w", errs.BadRequest, err)
	}
	if next.Notify.URL != nil {
		next.Notify.URL = &s.Notify.URL
	}
	if next.Fallback.Rules != nil {
		cp := cloneRules(s.Fallback.Rules)
		next.Fallback.Rules = &cp
	}
	b, err := json.Marshal(next)
	if err != nil {
		return Settings{}, err
	}
	if err := m.st.PutSetting(ctx, key, string(b)); err != nil {
		return Settings{}, err
	}
	m.changed = next
	return s, nil
}

func keep[T any](dst **T, v *T) {
	if v != nil {
		*dst = v
	}
}

var topicRe = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func (m *Manager) clean(s Settings) (Settings, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(s.Notify.URL), "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return s, fmt.Errorf("the ntfy server must look like %s", DefaultURL)
	}
	s.Notify.URL = u.String()
	for _, v := range []float64{s.Budget.WarnPct, s.Budget.StopPct, s.Budget.SubWarnPct, s.Budget.WeekWarnPct, s.Budget.WeekStopPct, s.Budget.AccountWeekStopPct} {
		if !ValidPct(v) {
			return s, fmt.Errorf("a budget is a percentage from 0 to 1000")
		}
	}
	if s.Notify.Topic != "" && !topicRe.MatchString(s.Notify.Topic) {
		return s, fmt.Errorf("a topic has only letters, digits, - and _ (64 at most)")
	}
	s.Fallback, err = cleanFallback(s.Fallback)
	if err != nil {
		return s, err
	}
	s.Runtime, err = cleanRuntime(s.Runtime)
	if err != nil {
		return s, err
	}
	if s.SessionsRetentionDays < 0 || s.SessionsRetentionDays > 3650 {
		return s, fmt.Errorf("sessions_retention_days must be between 0 (forever) and 3650")
	}
	if s.AttachmentsRetentionDays < 0 || s.AttachmentsRetentionDays > 3650 {
		return s, fmt.Errorf("attachments_retention_days must be between 0 (forever) and 3650")
	}
	return s, nil
}

func cleanRuntime(r RuntimeSettings) (RuntimeSettings, error) {
	cleanOne := func(name, v string) (string, error) {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			return RuntimeACP, nil
		}
		if v != RuntimeACP && v != RuntimePTY {
			return "", fmt.Errorf("runtime for %s must be acp or pty", name)
		}
		return v, nil
	}
	var err error
	if r.Agy, err = cleanOne("agy", r.Agy); err != nil {
		return r, err
	}
	if r.OpenCode, err = cleanOne("opencode", r.OpenCode); err != nil {
		return r, err
	}
	if r.Codex, err = cleanOne("codex", r.Codex); err != nil {
		return r, err
	}
	return r, nil
}

func validAgentKind(k string) bool {
	switch k {
	case "claude", "agy", "codex", "opencode":
		return true
	}
	return false
}

func cleanFallback(f Fallback) (Fallback, error) {
	if f.Mode == "" {
		f.Mode = FallbackModeBoth
	}
	switch f.Mode {
	case FallbackModeOff, FallbackModeFactory, FallbackModeBoth:
	default:
		return f, fmt.Errorf("fallback mode must be off, factory, or both")
	}
	if f.MaxHops <= 0 {
		f.MaxHops = 2
	}
	if f.MaxHops > 4 {
		return f, fmt.Errorf("fallback max_hops must be between 1 and 4")
	}
	if len(f.Rules) > 20 {
		return f, fmt.Errorf("at most 20 fallback rules are allowed")
	}
	cleaned := make([]FallbackRule, 0, len(f.Rules))
	for _, r := range f.Rules {
		fk := strings.ToLower(strings.TrimSpace(r.FromKind))
		if !validAgentKind(fk) {
			return f, fmt.Errorf("invalid fallback source kind %q", r.FromKind)
		}
		fm := strings.TrimSpace(r.FromModel)
		if len(fm) > 80 {
			return f, fmt.Errorf("fallback from_model is too long")
		}
		if len(r.Chain) == 0 {
			return f, fmt.Errorf("fallback rule for %s needs at least one replacement", fk)
		}
		if len(r.Chain) > 6 {
			return f, fmt.Errorf("at most 6 targets per fallback chain")
		}
		chain := make([]FallbackTarget, 0, len(r.Chain))
		for _, t := range r.Chain {
			tk := strings.ToLower(strings.TrimSpace(t.Kind))
			if !validAgentKind(tk) {
				return f, fmt.Errorf("invalid fallback target kind %q", t.Kind)
			}
			tm := strings.TrimSpace(t.Model)
			te := strings.TrimSpace(t.Effort)
			tmode := strings.TrimSpace(t.Mode)
			if len(tm) > 80 || len(te) > 30 || len(tmode) > 30 {
				return f, fmt.Errorf("fallback target field is too long")
			}
			chain = append(chain, FallbackTarget{Kind: tk, Model: tm, Effort: te, Mode: tmode})
		}
		cleaned = append(cleaned, FallbackRule{FromKind: fk, FromModel: fm, Chain: chain})
	}
	f.Rules = cleaned
	return f, nil
}

// ValidPct reports whether v can be a budget. Above 100 % of a 5-hour
// window is fine: a long task may run through several windows.
func ValidPct(v float64) bool { return v >= 0 && v <= 1000 }

// newTopic is unguessable: it is all that protects what is sent.
func newTopic() string { return "tofu-" + strings.ToLower(rand.Text()) }
