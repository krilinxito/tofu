package integrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResolveCLIAndInstalledAgents(t *testing.T) {
	tmp := t.TempDir()
	customBin := filepath.Join(tmp, "my-codex.exe")
	if err := os.WriteFile(customBin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	probe := &CLIProbe{
		Integrator: Integrator{Home: tmp, Exe: filepath.Join(tmp, "tofu.exe")},
		Overrides:  map[string]string{"codex": `"` + customBin + `" --flag`},
		Opts: CLIProbeOpts{
			LookPath: func(file string) (string, error) {
				if file == "claude" {
					return "/usr/bin/claude", nil
				}
				return "", errors.New("not found")
			},
			Find: func(agent string) (string, error) {
				if agent == "opencode" {
					return filepath.Join(tmp, "opencode-cli.exe"), nil
				}
				return "", errors.New("not found")
			},
		},
	}

	got := probe.InstalledAgents(true)
	want := []string{"claude", "opencode", "codex", "shell"}
	if !slices.Equal(got, want) {
		t.Fatalf("InstalledAgents = %v, want %v", got, want)
	}
	// agy is NOT installed so it must not appear in Agents or Commands.
	cmds := probe.Commands(false)
	if _, ok := cmds["agy"]; ok {
		t.Fatalf("uninstalled agy leaked into Commands: %v", cmds)
	}
	if cmds["claude"] != "claude" {
		t.Fatalf("claude cmd = %q, want claude", cmds["claude"])
	}
	if !strings.Contains(cmds["codex"], "my-codex.exe") {
		t.Fatalf("codex cmd = %q, want custom override", cmds["codex"])
	}
}

func TestParseSemverAndOutdatedWarning(t *testing.T) {
	maj, min, pat, ok := ParseSemver("2.1.348 (Claude Code)")
	if !ok || maj != 2 || min != 1 || pat != 348 {
		t.Fatalf("ParseSemver failed: %d.%d.%d ok=%v", maj, min, pat, ok)
	}
	if w, _ := CheckOutdated("claude", "2.1.348 (Claude Code)"); w != "" {
		t.Fatalf("unexpected outdated warning for 2.1.348: %q", w)
	}
	w, hint := CheckOutdated("claude", "1.0.95 (Claude Code)")
	if w == "" || hint != "claude update" {
		t.Fatalf("expected outdated warning & hint for 1.0.95, got w=%q hint=%q", w, hint)
	}
	w2, hint2 := CheckOutdated("claude", "2.0.14 (Claude Code)")
	if w2 == "" || hint2 == "" {
		t.Fatalf("expected outdated warning for 2.0.14, got w=%q hint=%q", w2, hint2)
	}
}

func TestCLIProbeStatusAndOneClickConnect(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(home, "tofu.exe")

	mcpRegistered := false
	versionCalls := 0
	var cmds [][]string

	probe := &CLIProbe{
		Integrator: Integrator{Home: home, Exe: exe},
		TTL:        time.Hour,
		Opts: CLIProbeOpts{
			LookPath: func(file string) (string, error) {
				if file == "claude" {
					return "/bin/claude", nil
				}
				return "", errors.New("not found")
			},
			Find: func(agent string) (string, error) {
				return "", errors.New("not found")
			},
			RunCmd: func(_ context.Context, name string, args ...string) ([]byte, error) {
				cmds = append(cmds, append([]string{name}, args...))
				if len(args) == 1 && args[0] == "--version" {
					versionCalls++
					return []byte("2.0.5 (Claude Code)\n"), nil
				}
				if len(args) >= 2 && args[0] == "mcp" && args[1] == "get" {
					if mcpRegistered {
						return []byte("tofu: stdio " + exe + " mcp\n"), nil
					}
					return []byte("not found"), errors.New("exit 1")
				}
				if len(args) >= 2 && args[0] == "mcp" && args[1] == "add" {
					mcpRegistered = true
					return []byte("added tofu"), nil
				}
				return []byte(""), nil
			},
		},
	}

	ctx := context.Background()
	st := probe.Status(ctx, true)
	if len(st) != len(CLIAgents) {
		t.Fatalf("len(Status) = %d, want %d", len(st), len(CLIAgents))
	}
	var claude CLIStatus
	for _, s := range st {
		if s.Agent == "claude" {
			claude = s
		} else if s.Installed {
			t.Fatalf("unexpected installed CLI: %+v", s)
		}
	}
	if !claude.Installed || claude.HooksConnected || claude.MCPConnected {
		t.Fatalf("before connect: %+v", claude)
	}
	if claude.OutdatedWarning == "" || claude.UpdateHint != "claude update" {
		t.Fatalf("expected outdated warning before connect: %+v", claude)
	}

	// Second call without refresh uses cache (no extra --version exec).
	_ = probe.Status(ctx, false)
	if versionCalls != 1 {
		t.Fatalf("versionCalls = %d, want 1 (cached)", versionCalls)
	}

	// 1-click connect installs hooks, MCP, and bundled skill.
	after := probe.Connect(ctx, []string{"claude"})
	var claudeAfter CLIStatus
	for _, s := range after {
		if s.Agent == "claude" {
			claudeAfter = s
		}
	}
	if !claudeAfter.Installed || !claudeAfter.HooksConnected || !claudeAfter.MCPConnected || claudeAfter.Error != "" {
		t.Fatalf("after connect: %+v", claudeAfter)
	}
	if _, err := os.Stat(probe.Integrator.SkillPath("claude")); err != nil {
		t.Fatalf("expected bundled tofu skill installed: %v", err)
	}
}
