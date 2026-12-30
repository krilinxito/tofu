// Package config loads Tofu's TOML configuration (DESIGN §21).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

const DefaultListen = "127.0.0.1:47800"

type Config struct {
	OwnerLogin string           `toml:"owner_login"`
	Listen     string           `toml:"listen"`
	Device     Device           `toml:"device"`
	Mux        Mux              `toml:"mux"`
	Projects   []Project        `toml:"projects"`
	Sessions   Sessions         `toml:"sessions"`
	Notify     Notify           `toml:"notify"`
	Power      Power            `toml:"power"`
	Budget     Budget           `toml:"budget"`
	Agents     map[string]Agent `toml:"agents"`
	// CORSOrigins are extra browser origins allowed to call the API (§12 S10).
	CORSOrigins []string `toml:"cors_origins"`
}

type Device struct {
	Name string   `toml:"name"`
	Tags []string `toml:"tags"`
}

type Mux struct {
	Backend    string `toml:"backend"` // auto | psmux | tmux
	Binary     string `toml:"binary"`
	ServerName string `toml:"server_name"`
}

type Sessions struct {
	// RetentionDays keeps ended sessions in history; 0 = forever.
	// Nil (unset) means DefaultRetentionDays (180).
	RetentionDays *int `toml:"retention_days"`
	// AttachmentsRetentionDays prunes .tofu/attachments/ files older than this;
	// 0 = forever. Nil (unset) means DefaultAttachmentsRetentionDays (30).
	AttachmentsRetentionDays *int `toml:"attachments_retention_days"`
}

const (
	DefaultRetentionDays            = 180
	DefaultAttachmentsRetentionDays = 30
)

// Retention returns the effective history retention in days (0 = forever).
func (c *Config) Retention() int {
	if c.Sessions.RetentionDays == nil {
		return DefaultRetentionDays
	}
	return *c.Sessions.RetentionDays
}

// AttachmentsRetention returns the effective attachment retention in days (0 = forever).
func (c *Config) AttachmentsRetention() int {
	if c.Sessions.AttachmentsRetentionDays == nil {
		return DefaultAttachmentsRetentionDays
	}
	return *c.Sessions.AttachmentsRetentionDays
}

// Notify and Power are starting values: what the user changes in the app is
// kept in the database and wins (ADR 0009).
type Notify struct {
	URL   string `toml:"ntfy_url"`
	Topic string `toml:"ntfy_topic"` // setting one turns notifications on
	// IdleAfter: tell the user about a finished turn only if it took longer.
	IdleAfter *int `toml:"idle_after_minutes"`
}

type Power struct {
	KeepAwake    *bool `toml:"keep_awake"`
	ReleaseAfter *int  `toml:"release_after_minutes"`
}

// Budget is the starting default for every agent, in percent of the
// 5-hour and weekly subscription windows (DESIGN §18); 0 turns one off.
type Budget struct {
	WarnPct     *float64 `toml:"warn_pct"`
	StopPct     *float64 `toml:"stop_pct"`
	SubWarnPct  *float64 `toml:"subagent_warn_pct"`
	WeekWarnPct *float64 `toml:"week_warn_pct"`
	WeekStopPct *float64 `toml:"week_stop_pct"`

	AccountWeekStopPct *float64 `toml:"account_week_stop_pct"`
}

type Project struct {
	Slug string `toml:"slug"`
	Root string `toml:"root"`
}

type Agent struct {
	Enabled *bool  `toml:"enabled"`
	Command string `toml:"command"` // override, e.g. a full path
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidSlug reports whether s can be used in multiplexer session names.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// Path returns the config file path.
func Path() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// Load reads the config file. A missing file yields defaults.
func Load() (*Config, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	return LoadFile(p)
}

func LoadFile(path string) (*Config, error) {
	c := &Config{}
	_, err := toml.DecodeFile(path, c)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

func (c *Config) applyDefaults() {
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.Device.Name == "" {
		h, _ := os.Hostname()
		c.Device.Name = strings.ToLower(h)
	}
	if c.Mux.Backend == "" {
		c.Mux.Backend = "auto"
	}
	if c.Mux.ServerName == "" {
		c.Mux.ServerName = "tofu"
	}
}

func (c *Config) validate() error {
	host, _, ok := strings.Cut(c.Listen, ":")
	if !ok || host != "127.0.0.1" {
		return fmt.Errorf("listen %q: must bind 127.0.0.1 (DESIGN §12 S1)", c.Listen)
	}
	switch c.Mux.Backend {
	case "auto", "psmux", "tmux":
	default:
		return fmt.Errorf("mux.backend %q: want auto, psmux or tmux", c.Mux.Backend)
	}
	if c.Sessions.RetentionDays != nil && *c.Sessions.RetentionDays < 0 {
		return fmt.Errorf("sessions.retention_days must be >= 0")
	}
	if c.Sessions.AttachmentsRetentionDays != nil && *c.Sessions.AttachmentsRetentionDays < 0 {
		return fmt.Errorf("sessions.attachments_retention_days must be >= 0")
	}
	for name, n := range map[string]*int{
		"notify.idle_after_minutes": c.Notify.IdleAfter, "power.release_after_minutes": c.Power.ReleaseAfter,
	} {
		if n != nil && *n < 0 {
			return fmt.Errorf("%s must be >= 0", name)
		}
	}
	seen := map[string]bool{}
	for _, p := range c.Projects {
		if !ValidSlug(p.Slug) {
			return fmt.Errorf("project slug %q: use lowercase letters, digits and '-'", p.Slug)
		}
		if seen[p.Slug] {
			return fmt.Errorf("project slug %q: duplicate", p.Slug)
		}
		seen[p.Slug] = true
		if !filepath.IsAbs(p.Root) {
			return fmt.Errorf("project %q: root %q must be an absolute path", p.Slug, p.Root)
		}
	}
	return nil
}

// AgentEnabled reports whether an agent may be started (default true).
func (c *Config) AgentEnabled(name string) bool {
	a, ok := c.Agents[name]
	return !ok || a.Enabled == nil || *a.Enabled
}

// AgentCommand returns the command for an agent, or def if not overridden.
func (c *Config) AgentCommand(name, def string) string {
	if a, ok := c.Agents[name]; ok && a.Command != "" {
		return a.Command
	}
	return def
}

// APIURL is the loopback base URL agents and the CLI use.
func (c *Config) APIURL() string { return "http://" + c.Listen }
