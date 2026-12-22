// Package integrate adds Tofu's hooks and statusline to the agents' config
// files, and removes them again (DESIGN §9, ADR 0007). It only ever touches
// entries that run `tofu hook` or `tofu statusline`.
package integrate

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// Agents that can be integrated.
var Agents = []string{"claude", "agy"}

// Integrator edits the config under Home, pointing the agents at Exe.
type Integrator struct {
	Home string // user's home folder
	Exe  string // absolute path of the tofu binary
	// ClaudeDir overrides ~/.claude (Claude Code's CLAUDE_CONFIG_DIR).
	ClaudeDir string
}

// Change is a config file and whether it was modified.
type Change struct {
	Path    string
	Changed bool
}

// Files lists the files Apply may change for an agent.
func (g Integrator) Files(kind string) []string {
	if kind == "claude" {
		dir := g.ClaudeDir
		if dir == "" {
			dir = filepath.Join(g.Home, ".claude")
		}
		return []string{filepath.Join(dir, "settings.json")}
	}
	return []string{
		filepath.Join(g.Home, ".gemini", "config", "hooks.json"),
		filepath.Join(g.Home, ".gemini", "antigravity-cli", "settings.json"),
	}
}

// Apply installs the integration of an agent, or removes it. Doing either
// twice changes nothing.
func (g Integrator) Apply(kind string, remove bool) ([]Change, error) {
	var edits []func(*object) error
	switch kind {
	case "claude":
		edits = append(edits, func(o *object) error {
			if err := g.claudeHooks(o, remove); err != nil {
				return err
			}
			return g.statusline(o, kind, remove)
		})
	case "agy":
		edits = append(edits,
			func(o *object) error { return g.agyHooks(o, remove) },
			func(o *object) error { return g.statusline(o, kind, remove) })
	default:
		return nil, fmt.Errorf("unknown agent %q (claude | agy)", kind)
	}
	var out []Change
	for i, path := range g.Files(kind) {
		if _, err := os.Stat(path); remove && os.IsNotExist(err) {
			continue
		}
		ch, err := editJSON(path, edits[i])
		if err != nil {
			return out, err
		}
		out = append(out, Change{path, ch})
	}
	if ch, err := g.EnsureSkill(kind, remove); err != nil {
		return out, err
	} else if ch.Path != "" && (!remove || ch.Changed) {
		out = append(out, ch)
	}
	return out, nil
}

// --- Claude Code hooks ---

type claudeHandler struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Async   bool     `json:"async,omitempty"`
	Timeout int      `json:"timeout"`
}

// claudeSync are the events where Claude ignores "async". Neither has a
// decision output.
var claudeSync = map[string]bool{"Interrupt": true, "SessionEnd": true}

func (g Integrator) claudeHooks(o *object, remove bool) error {
	var hooks object
	if raw, ok := o.get("hooks"); ok {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return fmt.Errorf("hooks: %w", err)
		}
	}
	// Take out every entry of ours first, so old paths and events that are no
	// longer used go away; then add the current ones.
	for _, m := range slices.Clone(hooks) {
		groups, err := dropOurs(m.val)
		if err != nil {
			return fmt.Errorf("hooks.%s: %w", m.key, err)
		}
		if groups == nil {
			continue // nothing of ours here
		}
		if len(groups) == 0 {
			hooks.del(m.key)
		} else {
			hooks.set(m.key, groups)
		}
	}
	if !remove {
		for _, ev := range agent.ClaudeEvents {
			var groups []json.RawMessage
			if raw, ok := hooks.get(ev); ok {
				if err := json.Unmarshal(raw, &groups); err != nil {
					return fmt.Errorf("hooks.%s: %w", ev, err)
				}
			}
			h := claudeHandler{Type: "command", Command: g.exe(), Args: []string{"hook", "claude"}, Async: !claudeSync[ev], Timeout: 5}
			groups = append(groups, encode(map[string]any{"hooks": []claudeHandler{h}}))
			hooks.set(ev, groups)
		}
	}
	if len(hooks) == 0 {
		o.del("hooks")
	} else {
		o.set("hooks", hooks)
	}
	return nil
}

// dropOurs removes Tofu's handlers from one event's matcher groups. It
// returns nil if there were none, so untouched events keep their exact text.
func dropOurs(raw json.RawMessage) ([]json.RawMessage, error) {
	var groups []json.RawMessage
	if err := json.Unmarshal(raw, &groups); err != nil {
		return nil, err
	}
	out, found := []json.RawMessage{}, false
	for _, gr := range groups {
		var o object
		var hs []json.RawMessage
		if json.Unmarshal(gr, &o) != nil {
			out = append(out, gr) // not something we wrote
			continue
		}
		if raw, ok := o.get("hooks"); !ok || json.Unmarshal(raw, &hs) != nil {
			out = append(out, gr)
			continue
		}
		keep := slices.DeleteFunc(slices.Clone(hs), func(h json.RawMessage) bool {
			var c claudeHandler
			return json.Unmarshal(h, &c) == nil && isTofu(strings.Join(append([]string{c.Command}, c.Args...), " "), "hook")
		})
		switch {
		case len(keep) == len(hs):
			out = append(out, gr)
		case len(keep) > 0:
			o.set("hooks", keep)
			out, found = append(out, encode(o)), true
		default:
			found = true
		}
	}
	if !found {
		return nil, nil
	}
	return out, nil
}

// --- Antigravity hooks ---

// agyHookName is Tofu's entry in hooks.json, which is keyed by hook name.
const agyHookName = "tofu"

func (g Integrator) agyHooks(o *object, remove bool) error {
	if remove {
		o.del(agyHookName)
		return nil
	}
	type handler struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	o.set(agyHookName, struct {
		Enabled      bool      `json:"enabled"`
		SessionStart []handler `json:"SessionStart"`
	}{true, []handler{{"command", g.shellExe() + " hook agy", 5}}})
	return nil
}

// --- statusline (both agents, §9.4) ---

// ChainPrefix marks a --chain value that is base64, which needs no quoting
// in any of the shells the agents use.
const ChainPrefix = "b64:"

func (g Integrator) statusline(o *object, kind string, remove bool) error {
	const key = "statusLine"
	var sl object
	if raw, ok := o.get(key); ok {
		if err := json.Unmarshal(raw, &sl); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	var cur string
	if raw, ok := sl.get("command"); ok {
		json.Unmarshal(raw, &cur)
	}
	prev := cur // the user's own command
	ours := isTofu(cur, "statusline")
	if ours {
		prev = chained(cur)
	}
	if remove {
		switch {
		case !ours:
		case prev == "":
			o.del(key)
		default:
			sl.set("command", prev)
			o.set(key, sl)
		}
		return nil
	}
	cmd := g.shellExe() + " statusline " + kind
	if prev != "" {
		cmd += " --chain " + ChainPrefix + base64.RawURLEncoding.EncodeToString([]byte(prev))
	}
	if len(sl) == 0 {
		sl.set("type", "command")
		if kind == "agy" {
			// Without a line of their own, keep agy's built-in one too.
			sl.set("stack_with_default", true)
		}
	}
	sl.set("command", cmd)
	o.set(key, sl)
	return nil
}

func chained(cmd string) string {
	_, v, ok := strings.Cut(cmd, " --chain "+ChainPrefix)
	if !ok {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(v))
	if err != nil {
		return ""
	}
	return string(b)
}

// --- recognising and writing commands ---

// exe is the binary's path with forward slashes: Git Bash, which runs
// Claude's shell commands on Windows, eats backslashes.
func (g Integrator) exe() string { return filepath.ToSlash(g.Exe) }

func (g Integrator) shellExe() string {
	if strings.ContainsAny(g.Exe, " ()&'") {
		return `"` + g.exe() + `"`
	}
	return g.exe()
}

// isTofu reports whether a command line runs `tofu <sub>`.
func isTofu(cmd, sub string) bool {
	cmd = strings.TrimSpace(cmd)
	var exe, rest string
	if q, ok := strings.CutPrefix(cmd, `"`); ok {
		exe, rest, _ = strings.Cut(q, `"`)
	} else if i := strings.Index(cmd, " "+sub); i >= 0 {
		// Exec-form commands aren't quoted, so the path may have spaces.
		exe, rest = cmd[:i], cmd[i:]
	}
	base := strings.ToLower(exe[strings.LastIndexAny(exe, `/\`)+1:])
	f := strings.Fields(rest)
	return (base == "tofu" || base == "tofu.exe") && len(f) > 0 && f[0] == sub
}
