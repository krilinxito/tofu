package integrate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

func setup(t *testing.T) Integrator {
	t.Helper()
	return Integrator{Home: t.TempDir(), Exe: filepath.FromSlash("C:/apps/tofu/tofu.exe")}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func apply(t *testing.T, g Integrator, kind string, remove bool) (changed bool) {
	t.Helper()
	cs, err := g.Apply(kind, remove)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		changed = changed || c.Changed
	}
	return changed
}

// The user's own settings, in an order and style json.Marshal wouldn't keep.
const claudeUser = `{
  "theme": "dark",
  "model": "opus",
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Edit|Write",
        "hooks": [
          {
            "type": "command",
            "command": "npx prettier --check . && echo <ok>"
          }
        ]
      }
    ]
  },
  "statusLine": {
    "type": "command",
    "command": "~/.claude/line.sh \"a b\" && true",
    "padding": 2
  },
  "big": 12345678901234567890
}
`

func TestClaudeRoundTrip(t *testing.T) {
	g := setup(t)
	path := g.Files("claude")[0]
	write(t, path, claudeUser)
	if !apply(t, g, "claude", false) {
		t.Fatal("nothing installed")
	}
	if read(t, path+BackupSuffix) != claudeUser {
		t.Fatal("no faithful backup")
	}
	got := read(t, path)
	var s struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []claudeHandler
		}
		StatusLine struct {
			Command string
			Padding int
		}
	}
	if err := json.Unmarshal([]byte(got), &s); err != nil {
		t.Fatal(err)
	}
	for _, ev := range agent.ClaudeEvents {
		gs := s.Hooks[ev]
		h := gs[len(gs)-1].Hooks[0]
		if h.Command != "C:/apps/tofu/tofu.exe" && filepath.Separator == '\\' || strings.Join(h.Args, " ") != "hook claude" {
			t.Errorf("%s: %+v", ev, h)
		}
		// Only async hooks are certain not to influence Claude (ADR 0007).
		if h.Async == (ev == "Interrupt" || ev == "SessionEnd") {
			t.Errorf("%s: async = %v", ev, h.Async)
		}
	}
	if len(s.Hooks["PostToolUse"]) != 2 || s.Hooks["PostToolUse"][0].Matcher != "Edit|Write" {
		t.Errorf("the user's hook changed: %+v", s.Hooks["PostToolUse"])
	}
	if s.StatusLine.Padding != 2 || chained(s.StatusLine.Command) != `~/.claude/line.sh "a b" && true` {
		t.Errorf("%+v", s.StatusLine)
	}
	if !strings.Contains(got, "&& echo <ok>") || !strings.Contains(got, "12345678901234567890") {
		t.Error("untouched values were rewritten")
	}

	if apply(t, g, "claude", false) || read(t, path) != got {
		t.Fatal("not idempotent")
	}
	// A moved binary replaces the old entries instead of adding more.
	g.Exe = filepath.FromSlash("D:/my apps/tofu.exe")
	apply(t, g, "claude", false)
	if s := read(t, path); strings.Contains(s, "C:/apps/tofu") || strings.Count(s, `"hook",`) != len(agent.ClaudeEvents) {
		t.Fatal(s)
	}
	if !apply(t, g, "claude", true) || read(t, path) != claudeUser {
		t.Fatalf("removing didn't restore the file:\n%s", read(t, path))
	}
	if apply(t, g, "claude", true) {
		t.Fatal("removing twice changed something")
	}
}

func TestAgyRoundTrip(t *testing.T) {
	g := setup(t)
	hooks, settings := g.Files("agy")[0], g.Files("agy")[1]
	const user = "{\n  \"model\": \"x\",\n  \"trustedWorkspaces\": [\n    \"C:\\\\code\"\n  ]\n}\n"
	write(t, settings, user)
	apply(t, g, "agy", false)
	h := map[string]map[string]any{}
	json.Unmarshal([]byte(read(t, hooks)), &h)
	// Only SessionStart: the other events need a decision (AGENTS.md rule 2).
	if len(h) != 1 || len(h["tofu"]) != 2 || h["tofu"]["SessionStart"] == nil {
		t.Fatalf("%v", h)
	}
	if s := read(t, settings); !strings.Contains(s, "statusline agy") || !strings.Contains(s, `"stack_with_default": true`) {
		t.Fatal(s)
	}
	if apply(t, g, "agy", false) {
		t.Fatal("not idempotent")
	}
	apply(t, g, "agy", true)
	if read(t, settings) != user || strings.TrimSpace(read(t, hooks)) != "{}" {
		t.Fatalf("%s\n%s", read(t, settings), read(t, hooks))
	}
}

func TestLeavesOddFilesAlone(t *testing.T) {
	g := setup(t)
	path := g.Files("claude")[0]
	for _, s := range []string{"{ // comment\n}", `["x"]`, `{"hooks": "x"}`, `{"hooks": {"Stop": 1}}`, `{"statusLine": true}`} {
		write(t, path, s)
		if _, err := g.Apply("claude", false); err == nil {
			t.Errorf("%s: accepted", s)
		}
		if read(t, path) != s {
			t.Errorf("%s: modified", s)
		}
	}
	// Removing must not create files.
	g = setup(t)
	apply(t, g, "agy", true)
	if _, err := os.Stat(filepath.Join(g.Home, ".gemini")); err == nil {
		t.Error("created config while removing")
	}
}

func TestIsTofu(t *testing.T) {
	for cmd, want := range map[string]bool{
		"C:/x/tofu.exe hook claude": true, `"D:/my apps/tofu.exe" hook agy`: true, "D:/my apps/tofu.exe hook claude": true,
		"tofu hook claude": true, "/usr/bin/tofu-lint hook x": false, "echo tofu hook": false, "": false, "tofu": false, `"`: false,
	} {
		if isTofu(cmd, "hook") != want {
			t.Errorf("%q: want %v", cmd, want)
		}
	}
}

func TestDefaultTofuSkill(t *testing.T) {
	g := setup(t)
	for _, kind := range []string{"claude", "agy"} {
		path := g.SkillPath(kind)
		if path == "" {
			t.Fatalf("%s: empty skill path", kind)
		}
		ch, err := g.EnsureSkill(kind, false)
		if err != nil || !ch.Changed {
			t.Fatalf("%s install: %+v %v", kind, ch, err)
		}
		if got := read(t, path); got != string(DefaultSkill) {
			t.Fatalf("%s content mismatch", kind)
		}
		// Idempotent on second call.
		if ch, err := g.EnsureSkill(kind, false); err != nil || ch.Changed {
			t.Fatalf("%s idempotent: %+v %v", kind, ch, err)
		}
		// Updates an older bundled version and keeps a backup.
		oldBundled := "---\nname: tofu\n---\nold\n<!-- tofu-bundled-skill: v0 -->\n"
		write(t, path, oldBundled)
		if ch, err := g.EnsureSkill(kind, false); err != nil || !ch.Changed {
			t.Fatalf("%s upgrade: %+v %v", kind, ch, err)
		}
		if read(t, path) != string(DefaultSkill) || read(t, path+BackupSuffix) != oldBundled {
			t.Fatalf("%s upgrade backup mismatch", kind)
		}
		// Remove removes Tofu's bundled skill cleanly.
		if ch, err := g.EnsureSkill(kind, true); err != nil || !ch.Changed {
			t.Fatalf("%s remove: %+v %v", kind, ch, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after remove", kind)
		}
		// User-authored custom tofu skill (no marker) is never overwritten or removed.
		custom := "---\nname: tofu\n---\nmy custom instructions\n"
		write(t, path, custom)
		if ch, err := g.EnsureSkill(kind, false); err != nil || ch.Changed || read(t, path) != custom {
			t.Fatalf("%s overwrote custom skill: %+v %v", kind, ch, err)
		}
		if ch, err := g.EnsureSkill(kind, true); err != nil || ch.Changed || read(t, path) != custom {
			t.Fatalf("%s removed custom skill: %+v %v", kind, ch, err)
		}
	}
}
