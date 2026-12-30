package integrate

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"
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
		case "opencode":
			// It has no "mcp remove", and Tofu doesn't edit its config.
			if already {
				st.Connected = true
				st.Error = `OpenCode has no command to remove a server: delete "tofu" from its opencode.json`
			}
			return st
		case "agy", "codex":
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
		// Without --global it writes to the folder the daemon runs in. Adding
		// again replaces the entry.
		addArgs = []string{"mcp", "add", "--global", "tofu", "--", exe, "mcp"}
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
	case "opencode":
		return checkOpenCode(ctx, bin, opts)
	case "agy", "codex":
		out, err := opts.run(ctx, bin, "mcp", "list")
		if err != nil {
			return false, err
		}
		return hasTofuServerLine(string(out)), nil
	default:
		return false, fmt.Errorf("unsupported agent %q", kind)
	}
}

// openCodeRetry is the pause before asking OpenCode again.
var openCodeRetry = 700 * time.Millisecond

// checkOpenCode asks up to three times: OpenCode loads a folder's servers in
// the background, and until then it says that there are none.
func checkOpenCode(ctx context.Context, bin string, opts MCPOpts) (bool, error) {
	for try := 1; ; try++ {
		out, err := opts.run(ctx, bin, "mcp", "list")
		if err != nil {
			return false, err
		}
		if hasTofuServerLine(string(out)) {
			return true, nil
		}
		if try == 3 {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(openCodeRetry):
		}
	}
}

var ansiCode = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// hasTofuServerLine finds a line about "tofu", also after a status mark, as
// in OpenCode's "✓ tofu  connected".
func hasTofuServerLine(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		line = ansiCode.ReplaceAllString(line, "")
		line = strings.TrimLeftFunc(line, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		fields := strings.Fields(strings.ToLower(line))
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
