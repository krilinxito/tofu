package main

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/ext"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

// defaultClaudeModels are Claude Code's standard aliases (`claude --help`, --model).
var defaultClaudeModels = []api.Model{
	{ID: "opus", Name: "Opus"},
	{ID: "sonnet", Name: "Sonnet"},
	{ID: "haiku", Name: "Haiku"},
}

type cachedModels struct {
	items []api.Model
	when  time.Time
}

// modelList answers GET /models/{kind}, probing each installed CLI's own
// read-only model listing (`agy models`, `opencode models`, `claude --help`)
// and caching non-empty results for up to an hour.
type modelList struct {
	mu    sync.Mutex
	cache map[string]cachedModels
}

func (m *modelList) get(ctx context.Context, kind string) ([]api.Model, error) {
	m.mu.Lock()
	if m.cache == nil {
		m.cache = map[string]cachedModels{}
	}
	if c, ok := m.cache[kind]; ok && len(c.items) > 0 && time.Since(c.when) < time.Hour {
		out := slices.Clone(c.items)
		m.mu.Unlock()
		return out, nil
	}
	m.mu.Unlock()

	var ms []api.Model
	switch kind {
	case "claude":
		ms = claudeModels(ctx)
	case "agy":
		ms = agyModels(ctx)
	case "opencode":
		ms = opencodeModels(ctx)
	case "codex":
		ms = codexModels(ctx)
	default:
		return []api.Model{}, nil
	}

	if len(ms) > 0 {
		m.mu.Lock()
		m.cache[kind] = cachedModels{items: slices.Clone(ms), when: time.Now()}
		m.mu.Unlock()
	}
	return ms, nil
}

func claudeModels(ctx context.Context) []api.Model {
	out := slices.Clone(defaultClaudeModels)
	if path, err := ext.Find("claude"); err == nil {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		helpOut, herr := exec.CommandContext(cctx, path, "--help").CombinedOutput()
		cancel()
		if herr == nil {
			out = parseClaudeHelpModels(string(helpOut))
		}
	}
	if configured := readClaudeConfiguredModel(userHome(), os.Getenv("CLAUDE_CONFIG_DIR")); configured != "" {
		if !slices.ContainsFunc(out, func(m api.Model) bool { return strings.EqualFold(m.ID, configured) }) {
			out = append([]api.Model{{ID: configured, Name: configured}}, out...)
		}
	}
	return out
}

// parseClaudeHelpModels detects the model aliases advertised by the installed
// `claude --help` (for example including `fable` only when the local CLI exposes it).
func parseClaudeHelpModels(help string) []api.Model {
	low := strings.ToLower(help)
	out := []api.Model{{ID: "opus", Name: "Opus"}}
	if strings.Contains(low, "'fable'") || strings.Contains(low, `"fable"`) {
		out = append(out, api.Model{ID: "fable", Name: "Fable"})
	}
	out = append(out,
		api.Model{ID: "sonnet", Name: "Sonnet"},
		api.Model{ID: "haiku", Name: "Haiku"},
	)
	return out
}

// readClaudeConfiguredModel reads only the non-secret `"model"` field from
// Claude Code's settings.json (never touches credentials/auth files).
func readClaudeConfiguredModel(home, claudeDir string) string {
	dir := claudeDir
	if dir == "" {
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Model)
}

func agyModels(ctx context.Context) []api.Model {
	path, err := ext.Find("agy")
	if err != nil {
		return []api.Model{}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "models").Output()
	if err != nil {
		return []api.Model{}
	}
	return parseAgyModels(string(out))
}

func opencodeModels(ctx context.Context) []api.Model {
	path, err := ext.Find("opencode")
	if err != nil {
		return []api.Model{}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "models").Output()
	if err != nil {
		return []api.Model{}
	}
	return parseOpenCodeModels(string(out))
}

// codexModels asks Codex which models the account may use: they depend on its
// plan. Nothing is sent to a model.
func codexModels(ctx context.Context) []api.Model {
	ms := []api.Model{}
	path, err := ext.Find("codex")
	if err != nil {
		return ms
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err = acp.CodexOnce(ctx, path, func(c *acp.CodexAppServerClient) error {
		for _, m := range c.Models(ctx) {
			ms = append(ms, api.Model{ID: m.ID, Name: cmp.Or(m.DisplayName, m.ID)})
		}
		return nil
	})
	if err != nil {
		slog.Debug("codex models", "err", err)
	}
	return ms
}

// parseOpenCodeModels reads "provider/model" lines from `opencode models`.
func parseOpenCodeModels(out string) []api.Model {
	ms := []api.Model{}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		id := strings.TrimSpace(line)
		if id == "" || strings.ContainsAny(id, " \t'\"") || strings.Contains(id, "..") || len(id) > 120 {
			continue
		}
		prov, mod, ok := strings.Cut(id, "/")
		if !ok || prov == "" || mod == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := mod
		if prov != "opencode" {
			name = prov + "/" + mod
		}
		ms = append(ms, api.Model{ID: id, Name: name})
	}
	return ms
}

// parseAgyModels reads "id<TAB>name" lines, skipping anything else.
func parseAgyModels(out string) []api.Model {
	ms := []api.Model{}
	for line := range strings.SplitSeq(out, "\n") {
		id, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		id, name = strings.TrimSpace(id), strings.TrimSpace(name)
		if ok && id != "" && name != "" && !strings.ContainsAny(id, " '\"") && len(id) <= 80 {
			ms = append(ms, withEffort(api.Model{ID: id, Name: name}))
		}
	}
	return ms
}

// withEffort tells which model and effort an agy model is: an id that ends
// in an effort and a name that ends in it in brackets, as "Gemini 4 Neon
// (High)". Others ("Orchestrator (Neon)") are models of their own.
func withEffort(m api.Model) api.Model {
	e := session.FixedEffort("agy", m.ID)
	open := strings.LastIndex(m.Name, " (")
	if e == "" || open <= 0 || !strings.EqualFold(m.Name[open+2:], e+")") {
		return m
	}
	m.Base, m.Effort = m.Name[:open], e
	return m
}
