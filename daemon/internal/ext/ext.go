// Package ext lists, exports and installs the user-level extensions of the
// agents: skills, MCP servers and plugins (DESIGN §19.1, ADR 0013).
//
// It is the second exception to S5: it writes only skill folders, in
// ~/.claude/skills and ~/.gemini/config/skills, and installs MCP servers
// and plugins with the agents' own commands. It never edits their config
// files, and MCP env and header values never leave the device.
package ext

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

const (
	Claude = "claude"
	Agy    = "agy"

	Skill  = "skill"
	MCP    = "mcp"
	Plugin = "plugin"
)

var (
	Agents   = []string{Claude, Agy}
	validTyp = []string{Skill, MCP, Plugin}
	// Names become folder names and command arguments.
	validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// Item is one extension of one agent on this device.
type Item struct {
	Agent       string `json:"agent"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Transport is the MCP transport ("stdio", "http", "sse", "ws", "sdk").
	Transport string `json:"transport,omitempty"`
	// Incompatible maps target agent names to the reason this item cannot
	// be copied to them (e.g. SSE or OAuth MCP servers on agy).
	Incompatible map[string]string `json:"incompatible,omitempty"`
	// Managed is "synced" when the agent syncs it itself: it is shown,
	// never offered or changed.
	Managed string `json:"managed,omitempty"`
	Local   bool   `json:"local"` // the user keeps it on this device only
	// Hash compares the same item across devices and agents.
	Hash string `json:"hash"`
}

// Key names an item for the "only on this device" marks.
func (i Item) Key() string { return i.Agent + "/" + i.Type + "/" + i.Name }

// Runner runs an agent's own command. stdin may be "".
type Runner func(ctx context.Context, name string, args []string, stdin string) (string, error)

// Manager reads and changes the extensions of the agents of one user.
type Manager struct {
	Home      string // the user's home folder
	ClaudeDir string // CLAUDE_CONFIG_DIR, or "" for ~/.claude
	BackupDir string // where replaced skills go
	MarksFile string // the "only on this device" marks
	Run       Runner
	Installed func(agent string) bool // the agent's command is here

	mu      sync.Mutex
	plugins []Item // cached `claude plugin list`
	at      time.Time
}

// Exec runs a command for real, with a time limit.
func Exec(ctx context.Context, name string, args []string, stdin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	path, err := Find(name)
	if err != nil {
		return "", fmt.Errorf("%w: %s isn't installed on this device", errs.Conflict, name)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1", "NO_COLOR=1")
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %v: %s", name, args[0], err, strings.TrimSpace(lastLines(string(out), 6)))
	}
	return string(out), nil
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

// HasCommand reports whether an agent's command is installed.
func HasCommand(agent string) bool {
	_, err := Find(agent)
	return err == nil
}

// Find looks for an agent's command on PATH, then where its installer puts
// it: a daemon started at login may have a shorter PATH than a terminal.
func Find(agent string) (string, error) {
	if p, err := exec.LookPath(agent); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	dirs := []string{filepath.Join(home, ".local", "bin")}
	if agent == "opencode" {
		dirs = append(dirs, filepath.Join(home, ".opencode", "bin"))
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		dirs = append(dirs, filepath.Join(d, agent, "bin"))
		if agent == "opencode" {
			p := filepath.Join(d, "Programs", "ai.opencode.desktop", "resources", "opencode-cli.exe")
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				return p, nil
			}
		}
	}
	if d := os.Getenv("APPDATA"); d != "" {
		dirs = append(dirs, filepath.Join(d, "npm"))
	}
	for _, d := range dirs {
		for _, ext := range []string{".exe", ".cmd", ""} {
			p := filepath.Join(d, agent+ext)
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				return p, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func (m *Manager) claudeDir() string {
	if m.ClaudeDir != "" {
		return m.ClaudeDir
	}
	return filepath.Join(m.Home, ".claude")
}

// List returns every extension of the agents installed here.
func (m *Manager) List(ctx context.Context, local map[string]bool) ([]Item, error) {
	var out []Item
	for _, a := range Agents {
		if m.Installed != nil && !m.Installed(a) {
			continue
		}
		skills, err := m.skills(a)
		if err != nil {
			return nil, err
		}
		servers, err := m.servers(a)
		if err != nil {
			return nil, err
		}
		out = append(out, skills...)
		for name, s := range servers {
			out = append(out, Item{
				Agent: a, Type: MCP, Name: name, Description: s.summary(),
				Transport: s.Transport, Incompatible: s.incompatibleMap(), Hash: s.hash(),
			})
		}
		if a == Claude {
			out = append(out, m.claudePlugins(ctx)...)
		}
	}
	for i := range out {
		out[i].Local = local[out[i].Key()]
	}
	slices.SortFunc(out, func(a, b Item) int { return strings.Compare(a.Key(), b.Key()) })
	return out, nil
}

// check refuses an agent, type or name Tofu doesn't handle.
func check(agent, typ, name string) error {
	switch {
	case !slices.Contains(Agents, agent):
		return fmt.Errorf("%w: unknown agent %q", errs.BadRequest, agent)
	case !slices.Contains(validTyp, typ):
		return fmt.Errorf("%w: unknown kind of extension %q", errs.BadRequest, typ)
	case typ == Plugin && !validPlugin.MatchString(name),
		typ != Plugin && !validName.MatchString(name),
		strings.Contains(name, ".."):
		return fmt.Errorf("%w: invalid name", errs.BadRequest)
	}
	return nil
}

// Export is what one device sends another: never a secret value.
type Export struct {
	Type   string     `json:"type"`
	Files  []File     `json:"files,omitempty"`  // a skill
	Server *Server    `json:"server,omitempty"` // an MCP server
	Plugin *PluginRef `json:"plugin,omitempty"`
}

// Get exports one item. Items kept on this device, managed by the agent
// or unknown are refused.
func (m *Manager) Get(ctx context.Context, agent, typ, name string, local map[string]bool) (Export, error) {
	if err := check(agent, typ, name); err != nil {
		return Export{}, err
	}
	if local[agent+"/"+typ+"/"+name] {
		return Export{}, fmt.Errorf("%w: kept on this device only", errs.Forbidden)
	}
	switch typ {
	case Skill:
		files, err := m.readSkill(agent, name)
		return Export{Type: Skill, Files: files}, err
	case MCP:
		servers, err := m.servers(agent)
		if err != nil {
			return Export{}, err
		}
		s, ok := servers[name]
		if !ok {
			return Export{}, fmt.Errorf("%w: no MCP server %s", errs.NotFound, name)
		}
		return Export{Type: MCP, Server: &s}, nil
	default:
		p, err := m.exportPlugin(ctx, agent, name)
		return Export{Type: Plugin, Plugin: p}, err
	}
}

// Install is what the user confirmed on the target device.
type Install struct {
	Export
	Values  map[string]string `json:"values,omitempty"` // MCP env and header values, typed on this device
	Replace bool              `json:"replace,omitempty"`
}

// Put installs one item for an agent of this device.
func (m *Manager) Put(ctx context.Context, agent, typ, name string, in Install) (Item, error) {
	if err := check(agent, typ, name); err != nil {
		return Item{}, err
	}
	if in.Type != typ {
		return Item{}, fmt.Errorf("%w: the body is a %s", errs.BadRequest, in.Type)
	}
	if m.Installed != nil && !m.Installed(agent) {
		return Item{}, fmt.Errorf("%w: %s isn't installed on this device", errs.Conflict, agent)
	}
	var err error
	switch typ {
	case Skill:
		err = m.installSkill(agent, name, in.Files, in.Replace)
	case MCP:
		err = m.installServer(ctx, agent, name, in.Server, in.Values, in.Replace)
	default:
		err = m.installPlugin(ctx, agent, name, in.Plugin)
	}
	if err != nil {
		return Item{}, err
	}
	items, err := m.List(ctx, nil)
	if err != nil {
		return Item{}, err
	}
	for _, i := range items {
		if i.Agent == agent && i.Type == typ && i.Name == name {
			return i, nil
		}
	}
	return Item{}, fmt.Errorf("installed, but %s doesn't list it yet", agent)
}

func hashOf(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// Marks reads the "only on this device" marks.
func (m *Manager) Marks() map[string]bool {
	marks := map[string]bool{}
	if m.MarksFile == "" {
		return marks
	}
	b, err := os.ReadFile(m.MarksFile)
	if err == nil {
		var keys []string
		json.Unmarshal(b, &keys)
		for _, k := range keys {
			marks[k] = true
		}
	}
	return marks
}

// SetLocal marks an item as kept on this device, or clears the mark.
func (m *Manager) SetLocal(agent, typ, name string, local bool) error {
	if err := check(agent, typ, name); err != nil {
		return err
	}
	if m.MarksFile == "" {
		return fmt.Errorf("%w: no place to keep marks", errs.Conflict)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	marks := m.Marks()
	key := agent + "/" + typ + "/" + name
	if local {
		marks[key] = true
	} else {
		delete(marks, key)
	}
	keys := make([]string, 0, len(marks))
	for k := range marks {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	b, _ := json.MarshalIndent(keys, "", "  ")
	tmp := m.MarksFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.MarksFile)
}
