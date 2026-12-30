package integrate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/ext"
)

// CLIAgents are the coding agent CLIs Tofu probes for installation, version,
// hooks, and MCP registration.
var CLIAgents = []string{"claude", "agy", "opencode", "codex"}

// CLIStatus describes the real installation and integration state of one
// coding agent CLI on this device.
type CLIStatus struct {
	Agent           string `json:"agent"`
	Installed       bool   `json:"installed"`
	BinaryPath      string `json:"binary_path,omitempty"`
	Version         string `json:"version,omitempty"`
	HooksSupported  bool   `json:"hooks_supported,omitempty"`
	HooksConnected  bool   `json:"hooks_connected"`
	MCPConnected    bool   `json:"mcp_connected"`
	OutdatedWarning string `json:"outdated_warning,omitempty"`
	UpdateHint      string `json:"update_hint,omitempty"`
	Error           string `json:"error,omitempty"`
}

// CLIProbeOpts customizes binary lookup and command execution (primarily for tests).
type CLIProbeOpts struct {
	LookPath func(file string) (string, error)
	Find     func(agent string) (string, error)
	RunCmd   func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (o CLIProbeOpts) lookPath(file string) (string, error) {
	if o.LookPath != nil {
		return o.LookPath(file)
	}
	return exec.LookPath(file)
}

func (o CLIProbeOpts) find(agent string) (string, error) {
	if o.Find != nil {
		return o.Find(agent)
	}
	return ext.Find(agent)
}

func (o CLIProbeOpts) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if o.RunCmd != nil {
		return o.RunCmd(ctx, name, args...)
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, name, args...).CombinedOutput()
}

// SupportsHooks reports whether Tofu registers observe-only hooks/statusline
// for the given agent kind.
func SupportsHooks(kind string) bool {
	return kind == "claude" || kind == "agy"
}

// firstCommandToken extracts the executable token from a configured command
// string, handling leading single or double quotes.
func firstCommandToken(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		if end := strings.IndexByte(s[1:], q); end >= 0 {
			return s[1 : 1+end]
		}
		return strings.Trim(s, `"'`)
	}
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i]
	}
	return s
}

// ResolveCLI checks whether a coding agent CLI is actually installed on this
// device via an explicit config override, PATH lookup, or known installer
// locations (`ext.Find`). Returns the resolved binary path and true if found.
func ResolveCLI(kind, override string, opts CLIProbeOpts) (string, bool) {
	if tok := firstCommandToken(override); tok != "" {
		if st, err := os.Stat(tok); err == nil && !st.IsDir() {
			return tok, true
		}
		if p, err := opts.lookPath(tok); err == nil {
			return p, true
		}
		return "", false
	}
	if p, err := opts.lookPath(kind); err == nil {
		return p, true
	}
	if p, err := opts.find(kind); err == nil {
		return p, true
	}
	return "", false
}

// CheckHooks inspects an agent's config file (read-only) and reports whether
// Tofu's observe-only hooks are currently registered.
func (g Integrator) CheckHooks(kind string) bool {
	switch kind {
	case "claude":
		files := g.Files("claude")
		if len(files) == 0 {
			return false
		}
		raw, err := os.ReadFile(files[0])
		if err != nil {
			return false
		}
		var root object
		if err := json.Unmarshal(raw, &root); err != nil {
			return false
		}
		hooksRaw, ok := root.get("hooks")
		if !ok {
			return false
		}
		var hooks object
		if err := json.Unmarshal(hooksRaw, &hooks); err != nil {
			return false
		}
		for _, m := range hooks {
			var groups []json.RawMessage
			if json.Unmarshal(m.val, &groups) != nil {
				continue
			}
			for _, gr := range groups {
				var o object
				var hs []json.RawMessage
				if json.Unmarshal(gr, &o) != nil {
					continue
				}
				if hraw, ok := o.get("hooks"); !ok || json.Unmarshal(hraw, &hs) != nil {
					continue
				}
				for _, h := range hs {
					var c claudeHandler
					if json.Unmarshal(h, &c) == nil && isTofu(strings.Join(append([]string{c.Command}, c.Args...), " "), "hook") {
						return true
					}
				}
			}
		}
		return false

	case "agy":
		files := g.Files("agy")
		if len(files) == 0 {
			return false
		}
		raw, err := os.ReadFile(files[0])
		if err != nil {
			return false
		}
		var root object
		if err := json.Unmarshal(raw, &root); err != nil {
			return false
		}
		tofuRaw, ok := root.get(agyHookName)
		if !ok {
			return false
		}
		var entry struct {
			Enabled      bool `json:"enabled"`
			SessionStart []struct {
				Command string `json:"command"`
			} `json:"SessionStart"`
		}
		if json.Unmarshal(tofuRaw, &entry) != nil || !entry.Enabled {
			return false
		}
		for _, h := range entry.SessionStart {
			if isTofu(h.Command, "hook") {
				return true
			}
		}
		return false
	default:
		return false
	}
}

var semverRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// ParseSemver extracts the first MAJOR.MINOR.PATCH triple from a CLI version string.
func ParseSemver(s string) (major, minor, patch int, ok bool) {
	m := semverRe.FindStringSubmatch(s)
	if len(m) != 4 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return maj, min, pat, true
}

// CheckOutdated returns a calm warning and copyable update command hint when
// an installed CLI is known to be too old for current Tofu flags/features.
func CheckOutdated(kind, version string) (warning, hint string) {
	maj, min, _, ok := ParseSemver(version)
	if !ok {
		return "", ""
	}
	if kind == "claude" && (maj < 2 || (maj == 2 && min < 1)) {
		return fmt.Sprintf("Claude Code %s is outdated and may lack --effort or modern model aliases.", strings.TrimSpace(version)),
			"claude update"
	}
	return "", ""
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func shellQuotePath(p string) string {
	slash := filepath.ToSlash(p)
	if strings.ContainsAny(slash, " \t'\"") {
		return "'" + strings.ReplaceAll(slash, "'", `'\''`) + "'"
	}
	return slash
}

// CLIProbe caches binary installation and CLI health checks so `/api/v1/device`
// and `/api/v1/cli/status` stay fast without spawning subprocesses on every poll.
type CLIProbe struct {
	Integrator Integrator
	Overrides  map[string]string
	Enabled    map[string]bool // nil = all enabled
	Opts       CLIProbeOpts
	TTL        time.Duration
	Now        func() time.Time

	mu         sync.Mutex
	agents     []string
	cmds       map[string]string
	agentsAt   time.Time
	versions   map[string]cachedVersion // binaryPath -> cached --version
	statuses   []CLIStatus
	statusesAt time.Time
}

type cachedVersion struct {
	version string
	at      time.Time
}

func (p *CLIProbe) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *CLIProbe) ttl() time.Duration {
	if p.TTL > 0 {
		return p.TTL
	}
	return 5 * time.Minute
}

func (p *CLIProbe) enabled(kind string) bool {
	if p.Enabled == nil {
		return true
	}
	v, ok := p.Enabled[kind]
	if !ok {
		return true
	}
	return v
}

// probeBinariesLocked refreshes the installed agent list and command map.
func (p *CLIProbe) probeBinariesLocked() {
	agents := make([]string, 0, len(CLIAgents)+1)
	cmds := make(map[string]string, len(CLIAgents)+1)
	for _, kind := range CLIAgents {
		if !p.enabled(kind) {
			continue
		}
		ov := p.Overrides[kind]
		bin, ok := ResolveCLI(kind, ov, p.Opts)
		if !ok {
			continue
		}
		agents = append(agents, kind)
		switch {
		case ov != "":
			cmds[kind] = ov
		case p.Opts.LookPath != nil:
			if _, err := p.Opts.LookPath(kind); err == nil {
				cmds[kind] = kind
			} else {
				cmds[kind] = shellQuotePath(bin)
			}
		default:
			if _, err := exec.LookPath(kind); err == nil {
				cmds[kind] = kind
			} else {
				cmds[kind] = shellQuotePath(bin)
			}
		}
	}
	if p.enabled("shell") {
		agents = append(agents, "shell")
		cmds["shell"] = ""
	}
	p.agents = agents
	p.cmds = cmds
	p.agentsAt = p.now()
}

// InstalledAgents returns enabled agents whose binaries are actually installed
// on this device (`shell` is always included when enabled).
func (p *CLIProbe) InstalledAgents(refresh bool) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if refresh || p.agentsAt.IsZero() || p.now().Sub(p.agentsAt) > p.ttl() {
		p.probeBinariesLocked()
	}
	return slices.Clone(p.agents)
}

// Commands returns the launch command map for installed & enabled agents.
func (p *CLIProbe) Commands(refresh bool) map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if refresh || p.agentsAt.IsZero() || p.now().Sub(p.agentsAt) > p.ttl() {
		p.probeBinariesLocked()
	}
	out := make(map[string]string, len(p.cmds))
	for k, v := range p.cmds {
		out[k] = v
	}
	return out
}

func (p *CLIProbe) probeVersion(ctx context.Context, bin string, refresh bool) string {
	p.mu.Lock()
	if p.versions == nil {
		p.versions = map[string]cachedVersion{}
	}
	if !refresh {
		if cv, ok := p.versions[bin]; ok && p.now().Sub(cv.at) <= 2*p.ttl() {
			p.mu.Unlock()
			return cv.version
		}
	}
	p.mu.Unlock()

	out, err := p.Opts.run(ctx, bin, "--version")
	ver := ""
	if err == nil {
		ver = firstLine(out)
	}
	p.mu.Lock()
	p.versions[bin] = cachedVersion{version: ver, at: p.now()}
	p.mu.Unlock()
	return ver
}

// Status returns per-CLI installation, version, hooks, MCP, and outdated
// status for all enabled CLIs in CLIAgents.
func (p *CLIProbe) Status(ctx context.Context, refresh bool) []CLIStatus {
	p.mu.Lock()
	if !refresh && !p.statusesAt.IsZero() && p.now().Sub(p.statusesAt) <= p.ttl() {
		cached := slices.Clone(p.statuses)
		p.mu.Unlock()
		return cached
	}
	p.probeBinariesLocked()
	p.mu.Unlock()

	out := make([]CLIStatus, 0, len(CLIAgents))
	for _, kind := range CLIAgents {
		if !p.enabled(kind) {
			continue
		}
		out = append(out, p.checkOne(ctx, kind, refresh))
	}

	p.mu.Lock()
	p.statuses = slices.Clone(out)
	p.statusesAt = p.now()
	p.mu.Unlock()
	return out
}

func (p *CLIProbe) checkOne(ctx context.Context, kind string, refresh bool) CLIStatus {
	st := CLIStatus{
		Agent:          kind,
		HooksSupported: SupportsHooks(kind),
	}
	bin, ok := ResolveCLI(kind, p.Overrides[kind], p.Opts)
	if !ok {
		return st
	}
	st.Installed = true
	st.BinaryPath = bin
	st.Version = p.probeVersion(ctx, bin, refresh)
	if st.HooksSupported {
		st.HooksConnected = p.Integrator.CheckHooks(kind)
	}
	mcpOpts := MCPOpts{
		LookPath: func(string) (string, error) { return bin, nil },
		RunCmd:   p.Opts.RunCmd,
	}
	mcp := p.Integrator.CheckMCP(ctx, kind, mcpOpts)
	st.MCPConnected = mcp.Connected
	if mcp.Error != "" {
		st.Error = mcp.Error
	}
	st.OutdatedWarning, st.UpdateHint = CheckOutdated(kind, st.Version)
	return st
}

// Connect installs observe-only hooks/statusline (for claude/agy), bundled
// skills, and `tofu mcp` registration for the requested installed CLIs (or all
// installed enabled CLIs when targetAgents is empty) in one click.
func (p *CLIProbe) Connect(ctx context.Context, targetAgents []string) []CLIStatus {
	want := map[string]bool{}
	for _, a := range targetAgents {
		if k := strings.ToLower(strings.TrimSpace(a)); k != "" {
			want[k] = true
		}
	}

	p.mu.Lock()
	p.probeBinariesLocked()
	p.mu.Unlock()

	var connectedKinds []string
	errsByKind := map[string]string{}
	for _, kind := range CLIAgents {
		if !p.enabled(kind) {
			continue
		}
		if len(want) > 0 && !want[kind] {
			continue
		}
		bin, ok := ResolveCLI(kind, p.Overrides[kind], p.Opts)
		if !ok {
			continue
		}
		connectedKinds = append(connectedKinds, kind)
		var errs []string
		if SupportsHooks(kind) {
			if _, err := p.Integrator.Apply(kind, false); err != nil {
				errs = append(errs, "hooks: "+err.Error())
			}
		}
		mcpOpts := MCPOpts{
			LookPath: func(string) (string, error) { return bin, nil },
			RunCmd:   p.Opts.RunCmd,
		}
		mcp := p.Integrator.EnsureMCP(ctx, kind, false, true, mcpOpts)
		if mcp.Error != "" {
			errs = append(errs, "mcp: "+mcp.Error)
		}
		if len(errs) > 0 {
			errsByKind[kind] = strings.Join(errs, "; ")
		}
	}
	if len(connectedKinds) > 0 && p.Integrator.Home != "" {
		EnsureDefaultSkills(p.Integrator.Home, p.Integrator.ClaudeDir, connectedKinds)
	}

	statuses := p.Status(ctx, true)
	for i := range statuses {
		st := &statuses[i]
		if msg, ok := errsByKind[st.Agent]; ok {
			st.Error = msg
		} else if slices.Contains(connectedKinds, st.Agent) && !st.MCPConnected && st.Error == "" {
			st.Error = "Tofu was added, but " + st.Agent + " doesn't list it yet. Check again in a moment."
		}
	}
	return statuses
}
