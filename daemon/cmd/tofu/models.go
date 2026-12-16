package main

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

// claudeModels are Claude Code's own aliases for the latest of each model
// (`claude --help`, --model); any full model name works too.
var claudeModels = []api.Model{
	{ID: "opus", Name: "Opus"}, {ID: "fable", Name: "Fable"},
	{ID: "sonnet", Name: "Sonnet"}, {ID: "haiku", Name: "Haiku"},
}

// modelList answers GET /models/{kind}. agy's list comes from `agy models`,
// agy's own command, at most once an hour.
type modelList struct {
	mu   sync.Mutex
	agy  []api.Model
	when time.Time
}

func (m *modelList) get(ctx context.Context, kind string) ([]api.Model, error) {
	switch kind {
	case "claude":
		return claudeModels, nil
	case "agy":
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.agy == nil || time.Since(m.when) > time.Hour {
			if ms := agyModels(ctx); len(ms) > 0 || m.agy == nil {
				m.agy, m.when = ms, time.Now()
			}
		}
		return m.agy, nil
	}
	return []api.Model{}, nil
}

func agyModels(ctx context.Context) []api.Model {
	path, err := exec.LookPath("agy")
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
