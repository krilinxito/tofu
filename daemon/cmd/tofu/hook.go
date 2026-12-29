package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/integrate"
)

// Agents run these two commands, so they must be quick, quiet and unable to
// fail (DESIGN §9.4, ADR 0007).
const (
	hookBudget       = time.Second
	statuslineReport = 150 * time.Millisecond
	chainBudget      = 4 * time.Second // agy stops a statusline after 5 s
	maxStdin         = 16 << 20
)

// runHook forwards a hook's stdin to the daemon. It never prints anything:
// an agent could take output as an instruction.
func runHook(args []string) {
	time.AfterFunc(hookBudget, func() { os.Exit(0) })
	if len(args) != 1 || os.Getenv("TOFU_AGENT_ID") == "" {
		return // not started by Tofu
	}
	start := time.Now()
	b, err := io.ReadAll(io.LimitReader(os.Stdin, maxStdin))
	if err != nil {
		return
	}
	forward(os.Getenv("TOFU_API"), "hook", args[0], b, start, hookBudget)
}

// forward posts a payload to this device's daemon, ignoring failures.
func forward(base, source, kind string, body []byte, at time.Time, budget time.Duration) {
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		return // payloads hold prompts and code; they never leave the device
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/internal/"+source+"/"+kind, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderAgent, os.Getenv("TOFU_AGENT_ID"))
	req.Header.Set(api.HeaderTime, strconv.FormatInt(at.UnixMilli(), 10))
	// No proxy: HTTP_PROXY must not see this.
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	if res, err := client.Do(req); err == nil {
		res.Body.Close()
	}
}

// runStatusline reports to the daemon and prints the status line: the user's
// own (--chain) if they had one, else a short one inside Tofu.
func runStatusline(args []string) {
	if len(args) == 0 {
		return
	}
	kind, chain := args[0], ""
	if len(args) == 3 && args[1] == "--chain" {
		chain = decodeChain(args[2])
	}
	start := time.Now()
	b, err := io.ReadAll(io.LimitReader(os.Stdin, maxStdin))
	if err != nil {
		return
	}
	inTofu := os.Getenv("TOFU_AGENT_ID") != ""
	done := make(chan struct{})
	go func() {
		defer close(done)
		if inTofu {
			forward(os.Getenv("TOFU_API"), "statusline", kind, b, start, statuslineReport)
		} else if cfg, err := config.Load(); err == nil {
			// An agent Tofu didn't start: the daemon keeps only the account's
			// windows and how much it worked (DESIGN §18).
			forward(cfg.APIURL(), "statusline", kind, b, start, statuslineReport)
		}
	}()
	if chain != "" {
		runChain(kind, chain, b)
	} else if inTofu {
		fmt.Println(defaultLine(b))
	}
	<-done
}

func decodeChain(s string) string {
	enc, ok := strings.CutPrefix(s, integrate.ChainPrefix)
	if !ok {
		return s
	}
	b, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return ""
	}
	return string(b)
}

// runChain runs the user's own statusline command the way the agent would
// have, passing its exit code on.
func runChain(kind, command string, stdin []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), chainBudget)
	defer cancel()
	cmd := agentShell(ctx, kind, command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), os.Stdout, os.Stderr
	var exit *exec.ExitError
	if err := cmd.Run(); errors.As(err, &exit) {
		defer os.Exit(max(exit.ExitCode(), 1))
	}
}

func defaultLine(payload []byte) string {
	var p struct {
		Cost struct {
			Claude float64 `json:"total_cost_usd"`
			Agy    float64 `json:"total_usd"`
		} `json:"cost"`
		Context struct {
			Used float64 `json:"used_percentage"`
		} `json:"context_window"`
	}
	json.Unmarshal(payload, &p) // loosely: whatever is there
	line := "◆ tofu"
	if usd := p.Cost.Claude + p.Cost.Agy; usd > 0 {
		line += fmt.Sprintf(" · $%.2f", usd)
	}
	if p.Context.Used > 0 {
		line += fmt.Sprintf(" · %.0f%%", p.Context.Used)
	}
	return line
}

// runIntegrate installs or removes the hooks, statusline, skill, and default MCP server.
func runIntegrate(args []string) error {
	usage := errors.New("usage: tofu integrate [--agent claude|agy|codex|opencode] [--remove] [--no-mcp]")
	remove := false
	noMCP := false
	kinds := integrate.Agents
	explicit := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--remove":
			remove = true
		case args[i] == "--no-mcp":
			noMCP = true
		case args[i] == "--agent" && i+1 < len(args):
			i++
			kinds, explicit = []string{args[i]}, true
		default:
			return usage
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	g := integrate.Integrator{Home: home, Exe: exe, ClaudeDir: os.Getenv("CLAUDE_CONFIG_DIR")}
	for _, k := range kinds {
		if k != "claude" && k != "agy" {
			continue // codex/opencode only register MCP below
		}
		if _, err := exec.LookPath(k); err != nil && !explicit && !remove {
			fmt.Printf("%-7s not installed, skipped\n", k)
			continue
		}
		changes, err := g.Apply(k, remove)
		for _, c := range changes {
			what := "already up to date"
			if c.Changed {
				what = "updated"
			}
			fmt.Printf("%-7s %s: %s\n", k, what, c.Path)
		}
		if err != nil {
			return err
		}
	}
	if !noMCP {
		mcpTargets := integrate.MCPAgents
		if explicit {
			mcpTargets = kinds
		}
		ctx := context.Background()
		for _, k := range mcpTargets {
			st := g.EnsureMCP(ctx, k, remove, false, integrate.MCPOpts{})
			if !st.Installed {
				continue
			}
			switch {
			case st.Error != "":
				fmt.Printf("%-7s mcp warning: %s\n", k, st.Error)
			case remove && st.Changed:
				fmt.Printf("%-7s removed: tofu mcp server\n", k)
			case remove:
				fmt.Printf("%-7s already removed: tofu mcp server\n", k)
			case st.Changed:
				fmt.Printf("%-7s updated: tofu mcp server\n", k)
			default:
				fmt.Printf("%-7s already up to date: tofu mcp server\n", k)
			}
		}
	}
	if !remove {
		fmt.Println("Agents that are already running pick this up when they restart.")
	}
	return nil
}
