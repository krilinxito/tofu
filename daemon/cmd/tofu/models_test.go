package main

import (
	"os"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/api"
)

func TestParseAgyModels(t *testing.T) {
	b, err := os.ReadFile("../../../docs/samples/agy/models.txt")
	if err != nil {
		t.Fatal(err)
	}
	ms := parseAgyModels(string(b))
	if len(ms) < 5 || ms[0].ID == "" || ms[0].Name == "" {
		t.Fatalf("%+v", ms)
	}
	if got := parseAgyModels("Fetching available models...\nbad line\nx y\tName\nok\tOK\n"); len(got) != 1 || got[0].ID != "ok" {
		t.Fatalf("%+v", got)
	}
}

// agy lists one model per effort: each knows its base model and effort, so
// the client can show one model and an effort that picks the right id.
func TestAgyModelEfforts(t *testing.T) {
	b, err := os.ReadFile("../../../docs/samples/agy/models.txt")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]api.Model{}
	for _, m := range parseAgyModels(string(b)) {
		by[m.ID] = m
	}
	for id, want := range map[string][2]string{
		"gemini-4-neon-xhigh":          {"Gemini 4 Neon", "xhigh"},
		"gemini-4-neon-high":           {"Gemini 4 Neon", "high"},
		"claude-opus-5-5-low":          {"Claude Opus 5.5", "low"},
		"gemini-pro-orchestrator-neon": {"", ""}, // Neon is no effort
		"gemini-pro-orchestrator":      {"", ""},
	} {
		if m := by[id]; m.Base != want[0] || m.Effort != want[1] {
			t.Errorf("%s: %+v", id, m)
		}
	}
	// A name that doesn't say the id's effort isn't split.
	if m := withEffort(api.Model{ID: "x-high", Name: "X (Low)"}); m.Base != "" {
		t.Fatalf("%+v", m)
	}
}

func TestParseClaudeAndOpenCodeModels(t *testing.T) {
	withFable := parseClaudeHelpModels("--model <model> Use an alias (e.g. 'fable', 'opus', or 'sonnet')")
	if len(withFable) != 4 || withFable[1].ID != "fable" {
		t.Fatalf("with fable: %+v", withFable)
	}
	standard := parseClaudeHelpModels("--model <model> Use an alias (e.g. 'opus' or 'sonnet')")
	if len(standard) != 3 || standard[1].ID != "sonnet" {
		t.Fatalf("standard: %+v", standard)
	}

	oc := parseOpenCodeModels("opencode/big-pickle\nanthropic/claude-sonnet-4-5\nnot a model\n../bad\nopencode/big-pickle\n")
	if len(oc) != 2 || oc[0].ID != "opencode/big-pickle" || oc[0].Name != "big-pickle" || oc[1].Name != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("opencode models: %+v", oc)
	}
}
