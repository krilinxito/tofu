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
	Notify Notify `json:"notify"`
	Power  Power  `json:"power"`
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
	}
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
		return nil, fmt.Errorf("[notify] in config.toml: %w", err)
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
	return s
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
	if s.Notify.Topic != "" && !topicRe.MatchString(s.Notify.Topic) {
		return s, fmt.Errorf("a topic has only letters, digits, - and _ (64 at most)")
	}
	return s, nil
}

// newTopic is unguessable: it is all that protects what is sent.
func newTopic() string { return "tofu-" + strings.ToLower(rand.Text()) }
