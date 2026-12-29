package integrate

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEnsureMCPIdempotentAndOfficialCommands(t *testing.T) {
	ctx := context.Background()
	g := Integrator{Home: t.TempDir(), Exe: `C:\Program Files\Tofu\tofu.exe`}

	var calls [][]string
	registered := map[string]bool{}
	opts := MCPOpts{
		LookPath: func(file string) (string, error) {
			if file == "claude" || file == "agy" {
				return "/bin/" + file, nil
			}
			return "", errors.New("not found")
		},
		RunCmd: func(_ context.Context, name string, args ...string) ([]byte, error) {
			calls = append(calls, append([]string{name}, args...))
			cmd := strings.Join(args, " ")
			switch {
			case strings.HasSuffix(name, "claude") && cmd == "mcp get tofu":
				if registered["claude"] {
					return []byte("tofu:\n  Command: tofu.exe mcp\n"), nil
				}
				return []byte("No MCP server found with name: tofu"), errors.New("exit 1")
			case strings.HasSuffix(name, "claude") && strings.HasPrefix(cmd, "mcp add"):
				registered["claude"] = true
				return []byte("Added stdio MCP server tofu"), nil
			case strings.HasSuffix(name, "claude") && strings.HasPrefix(cmd, "mcp remove"):
				registered["claude"] = false
				return []byte("Removed"), nil
			case strings.HasSuffix(name, "agy") && cmd == "mcp list":
				if registered["agy"] {
					return []byte("tofu  stdio  enabled\n"), nil
				}
				return []byte("No MCP servers configured.\n"), nil
			case strings.HasSuffix(name, "agy") && strings.HasPrefix(cmd, "mcp add"):
				registered["agy"] = true
				return []byte("Added tofu"), nil
			case strings.HasSuffix(name, "agy") && strings.HasPrefix(cmd, "mcp remove"):
				registered["agy"] = false
				return []byte("Removed tofu"), nil
			}
			return nil, errors.New("unexpected command: " + name + " " + cmd)
		},
	}

	// 1. Install claude MCP
	st := g.EnsureMCP(ctx, "claude", false, false, opts)
	if !st.Installed || !st.Connected || !st.Changed || st.Error != "" {
		t.Fatalf("claude install: %+v", st)
	}
	wantClaudeAdd := []string{"/bin/claude", "mcp", "add", "--scope", "user", "tofu", "--", g.Exe, "mcp"}
	if !reflect.DeepEqual(calls[len(calls)-1], wantClaudeAdd) {
		t.Fatalf("claude add argv = %v, want %v", calls[len(calls)-1], wantClaudeAdd)
	}

	// 2. Second install is idempotent (Changed == false, no extra add)
	before := len(calls)
	st2 := g.EnsureMCP(ctx, "claude", false, false, opts)
	if !st2.Connected || st2.Changed || len(calls) != before+1 {
		t.Fatalf("claude idempotent: %+v calls=%v", st2, calls[before:])
	}

	// 3. Install agy MCP
	stAgy := g.EnsureMCP(ctx, "agy", false, false, opts)
	if !stAgy.Installed || !stAgy.Connected || !stAgy.Changed || stAgy.Error != "" {
		t.Fatalf("agy install: %+v", stAgy)
	}
	wantAgyAdd := []string{"/bin/agy", "mcp", "add", "tofu", g.Exe, "mcp"}
	if !reflect.DeepEqual(calls[len(calls)-1], wantAgyAdd) {
		t.Fatalf("agy add argv = %v, want %v", calls[len(calls)-1], wantAgyAdd)
	}

	// 4. Uninstalled CLI (codex) is cleanly skipped
	stCodex := g.EnsureMCP(ctx, "codex", false, false, opts)
	if stCodex.Installed || stCodex.Connected || stCodex.Changed || stCodex.Error != "" {
		t.Fatalf("codex skipped: %+v", stCodex)
	}

	// 5. Remove claude MCP
	stRm := g.EnsureMCP(ctx, "claude", true, false, opts)
	if !stRm.Installed || stRm.Connected || !stRm.Changed || stRm.Error != "" {
		t.Fatalf("claude remove: %+v", stRm)
	}
}
