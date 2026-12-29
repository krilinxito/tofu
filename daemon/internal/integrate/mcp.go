package integrate

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// MCPAgents are the agent CLIs that Tofu can register `tofu mcp` with using
// each CLI's own official `mcp add` / `mcp remove` commands (AGENTS.md rule 5).
var MCPAgents = []string{"claude", "agy", "codex", "opencode"}

// MCPStatus reports whether a CLI is installed and has the `tofu` MCP server
// registered.
type MCPStatus struct {
	Agent     string `json:"agent"`
	Installed bool   `json:"installed"`
	Connected bool   `json:"connected"`
	Changed   bool   `json:"changed,omitempty"`
	Error     string `json:"error,omitempty"`
}

// MCPOpts customizes command execution (used in tests so real CLIs/configs are
// never touched).
type MCPOpts struct {
	LookPath func(file string) (string, error)
	RunCmd   func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (o MCPOpts) lookPath(file string) (string, error) {
	if o.LookPath != nil {
		return o.LookPath(file)
	}
	return exec.LookPath(file)
}

func (o MCPOpts) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if o.RunCmd != nil {
		return o.RunCmd(ctx, name, args...)
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, name, args...).CombinedOutput()
}

// CheckMCP checks if `tofu` is registered as an MCP server in the given CLI
// using only its official read-only `mcp` subcommand.
func (g Integrator) CheckMCP(ctx context.Context, kind string, opts MCPOpts) MCPStatus {
	st := MCPStatus{Agent: kind}
	bin, err := opts.lookPath(kind)
	if err != nil {
		return st
	}
	st.Installed = true
	connected, checkErr := checkMCPRegistered(ctx, kind, bin, opts)
	st.Connected = connected
	if checkErr != nil && !connected {
		st.Error = strings.TrimSpace(checkErr.Error())
	}
	return st
}

// EnsureMCP registers or removes the `tofu` stdio MCP server via the agent's
// official CLI command. Never edits agent MCP config files directly.
func (g Integrator) EnsureMCP(ctx context.Context, kind string, remove, force bool, opts MCPOpts) MCPStatus {
	st := MCPStatus{Agent: kind}
	bin, err := opts.lookPath(kind)
	if err != nil {
		return st
	}
	st.Installed = true

	already, _ := checkMCPRegistered(ctx, kind, bin, opts)
	if remove {
		if !already && !force {
			return st
		}
		var rmArgs []string
		switch kind {
		case "claude":
			rmArgs = []string{"mcp", "remove", "--scope", "user", "tofu"}
		case "agy", "codex", "opencode":
			rmArgs = []string{"mcp", "remove", "tofu"}
		default:
			st.Error = fmt.Sprintf("unsupported MCP agent %q", kind)
			return st
		}
		if out, err := opts.run(ctx, bin, rmArgs...); err != nil {
			// Treat "not found" as already removed.
			low := strings.ToLower(string(out))
			if !strings.Contains(low, "not found") && !strings.Contains(low, "no mcp server") {
				st.Error = cleanCmdErr(out, err)
				return st
			}
		}
		st.Changed = already
		st.Connected = false
		return st
	}

	if already && !force {
		st.Connected = true
		return st
	}

	exe := g.Exe
	if exe == "" {
		st.Error = "tofu executable path is empty"
		return st
	}

	var addArgs []string
	switch kind {
	case "claude":
		if already {
			_, _ = opts.run(ctx, bin, "mcp", "remove", "--scope", "user", "tofu")
		}
		addArgs = []string{"mcp", "add", "--scope", "user", "tofu", "--", exe, "mcp"}
	case "agy":
		addArgs = []string{"mcp", "add", "tofu", exe, "mcp"}
	case "codex":
		if already {
			_, _ = opts.run(ctx, bin, "mcp", "remove", "tofu")
		}
		addArgs = []string{"mcp", "add", "tofu", "--", exe, "mcp"}
	case "opencode":
		if already {
			_, _ = opts.run(ctx, bin, "mcp", "remove", "tofu")
		}
		addArgs = []string{"mcp", "add", "tofu", "--", exe, "mcp"}
	default:
		st.Error = fmt.Sprintf("unsupported MCP agent %q", kind)
		return st
	}

	if out, err := opts.run(ctx, bin, addArgs...); err != nil {
		st.Error = cleanCmdErr(out, err)
		return st
	}
	st.Connected = true
	st.Changed = true
	return st
}

func checkMCPRegistered(ctx context.Context, kind, bin string, opts MCPOpts) (bool, error) {
	switch kind {
	case "claude":
		out, err := opts.run(ctx, bin, "mcp", "get", "tofu")
		if err == nil && strings.Contains(strings.ToLower(string(out)), "tofu") {
			return true, nil
		}
		return false, nil
	case "agy", "codex", "opencode":
		out, err := opts.run(ctx, bin, "mcp", "list")
		if err != nil {
			return false, err
		}
		return hasTofuServerLine(string(out)), nil
	default:
		return false, fmt.Errorf("unsupported agent %q", kind)
	}
}

func hasTofuServerLine(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.ToLower(strings.TrimSpace(line)))
		if len(fields) == 0 {
			continue
		}
		first := strings.TrimRight(fields[0], ":,")
		if first == "tofu" {
			return true
		}
	}
	return false
}

func cleanCmdErr(out []byte, err error) string {
	s := strings.TrimSpace(string(out))
	if s != "" {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = strings.TrimSpace(s[:i])
		}
		return s
	}
	return err.Error()
}
