package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Plugins: Claude to Claude only, through `claude plugin` (ADR 0013).

var (
	validPlugin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}@[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	validRepo   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}/[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// PluginRef is what installs a plugin elsewhere: its id and where its
// marketplace comes from.
type PluginRef struct {
	ID          string      `json:"id"` // name@marketplace
	Version     string      `json:"version,omitempty"`
	Marketplace Marketplace `json:"marketplace"`
}

type Marketplace struct {
	Name   string `json:"name"`
	Source string `json:"source"` // github | git | url
	Repo   string `json:"repo,omitempty"`
	URL    string `json:"url,omitempty"`
}

// addArg is what `claude plugin marketplace add` takes.
func (mk Marketplace) addArg() (string, error) {
	switch {
	case mk.Source == "github" && validRepo.MatchString(mk.Repo):
		return mk.Repo, nil
	case (mk.Source == "git" || mk.Source == "url") && strings.HasPrefix(mk.URL, "https://"):
		return mk.URL, nil
	}
	return "", fmt.Errorf("%w: marketplace %s comes from this device (%s), so it can't be added elsewhere", errs.Conflict, mk.Name, mk.Source)
}

type listed struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Scope   string `json:"scope"`
	Enabled bool   `json:"enabled"`
}

func parsePlugins(out string) []Item {
	var ps []listed
	if err := json.Unmarshal([]byte(jsonPart(out)), &ps); err != nil {
		slog.Warn("claude plugin list: unreadable", "err", err)
		return nil
	}
	var items []Item
	for _, p := range ps {
		name, market, _ := strings.Cut(p.ID, "@")
		it := Item{Agent: Claude, Type: Plugin, Name: p.ID, Hash: hashOf([]string{p.ID, p.Version})}
		if p.Version != "" && p.Version != "unknown" {
			it.Description = "v" + p.Version
		}
		switch {
		case market == "builtin":
			continue // every Claude Code has them
		case p.Scope == "synced" || market == "synced":
			it.Managed = "synced"
		case p.Scope != "user":
			continue // a project's own plugins travel with it
		}
		if name == "" || !validPlugin.MatchString(p.ID) && it.Managed == "" {
			continue
		}
		items = append(items, it)
	}
	return items
}

// jsonPart skips anything a command prints before its JSON.
func jsonPart(s string) string {
	if i := strings.IndexAny(s, "[{"); i > 0 {
		return s[i:]
	}
	return s
}

func (m *Manager) claudePlugins(ctx context.Context) []Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	if time.Since(m.at) < 30*time.Second && m.plugins != nil {
		return m.plugins
	}
	out, err := m.Run(ctx, "claude", []string{"plugin", "list", "--json"}, "")
	if err != nil {
		slog.Warn("claude plugin list", "err", err)
		return nil
	}
	m.plugins, m.at = parsePlugins(out), time.Now()
	return m.plugins
}

func (m *Manager) forget() {
	m.mu.Lock()
	m.plugins = nil
	m.mu.Unlock()
}

func (m *Manager) marketplaces(ctx context.Context) ([]Marketplace, error) {
	out, err := m.Run(ctx, "claude", []string{"plugin", "marketplace", "list", "--json"}, "")
	if err != nil {
		return nil, err
	}
	var ms []Marketplace
	if err := json.Unmarshal([]byte(jsonPart(out)), &ms); err != nil {
		return nil, fmt.Errorf("claude plugin marketplace list: %w", err)
	}
	return ms, nil
}

func (m *Manager) exportPlugin(ctx context.Context, agent, id string) (*PluginRef, error) {
	if agent != Claude {
		return nil, fmt.Errorf("%w: only Claude's plugins are shared for now", errs.BadRequest)
	}
	for _, p := range m.claudePlugins(ctx) {
		if p.Name != id {
			continue
		}
		if p.Managed != "" {
			return nil, fmt.Errorf("%w: %s is %s; it isn't Tofu's to copy", errs.Forbidden, id, p.Managed)
		}
		_, market, _ := strings.Cut(id, "@")
		ms, err := m.marketplaces(ctx)
		if err != nil {
			return nil, err
		}
		for _, mk := range ms {
			if mk.Name == market {
				if _, err := mk.addArg(); err != nil {
					return nil, err
				}
				return &PluginRef{ID: id, Version: strings.TrimPrefix(p.Description, "v"), Marketplace: mk}, nil
			}
		}
		return nil, fmt.Errorf("%w: marketplace %s not found", errs.NotFound, market)
	}
	return nil, fmt.Errorf("%w: no plugin %s", errs.NotFound, id)
}

func (m *Manager) installPlugin(ctx context.Context, agent, id string, ref *PluginRef) error {
	if agent != Claude {
		return fmt.Errorf("%w: plugins go to Claude Code only for now", errs.BadRequest)
	}
	if ref == nil || ref.ID != id || !validPlugin.MatchString(id) {
		return fmt.Errorf("%w: invalid plugin", errs.BadRequest)
	}
	_, market, _ := strings.Cut(id, "@")
	if ref.Marketplace.Name != market {
		return fmt.Errorf("%w: the plugin's marketplace doesn't match its id", errs.BadRequest)
	}
	arg, err := ref.Marketplace.addArg()
	if err != nil {
		return err
	}
	ms, err := m.marketplaces(ctx)
	if err != nil {
		return err
	}
	have := false
	for _, mk := range ms {
		have = have || mk.Name == market
	}
	defer m.forget()
	if !have {
		if _, err := m.Run(ctx, "claude", []string{"plugin", "marketplace", "add", arg}, ""); err != nil {
			return err
		}
	}
	_, err = m.Run(ctx, "claude", []string{"plugin", "install", "--scope", "user", id}, "")
	return err
}
