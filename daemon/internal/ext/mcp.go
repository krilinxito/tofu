package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Server is an MCP server's definition in neither agent's format, with the
// names of its env variables and headers but never their values.
type Server struct {
	Transport string   `json:"transport"` // stdio | http | sse | ws | sdk
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
	Env       []string `json:"env,omitempty"`
	Headers   []string `json:"headers,omitempty"`
	OAuth     bool     `json:"oauth,omitempty"` // true when the source entry has an oauth block (values never exported)
}

func (s Server) summary() string {
	switch s.Transport {
	case "stdio":
		return strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
	case "sdk":
		return "Built-in SDK server"
	default:
		return s.URL
	}
}

func (s Server) hash() string { return hashOf(s) }

// raw is one entry of either agent's file.
type raw struct {
	Type      string            `json:"type"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	URL       string            `json:"url"`
	ServerURL string            `json:"serverUrl"` // agy
	HTTPURL   string            `json:"httpUrl"`   // agy, older
	Env       map[string]string `json:"env"`
	Headers   map[string]string `json:"headers"`
	OAuth     json.RawMessage   `json:"oauth"`
}

func names(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func hasJSONObject(b json.RawMessage) bool {
	b = bytes.TrimSpace(b)
	return len(b) > 0 && string(b) != "null" && string(b) != "{}"
}

func (r raw) server() (Server, bool) {
	s := Server{
		Command: r.Command, Args: r.Args,
		Env: names(r.Env), Headers: names(r.Headers),
		OAuth: hasJSONObject(r.OAuth),
	}
	url := r.URL
	if url == "" {
		url = r.ServerURL
	}
	if url == "" {
		url = r.HTTPURL
	}
	typ := strings.ToLower(strings.TrimSpace(r.Type))
	switch {
	case typ == "sdk":
		s.Transport = "sdk"
	case r.Command != "":
		s.Transport = "stdio"
	case url != "" && (typ == "ws" || strings.HasPrefix(url, "ws://") || strings.HasPrefix(url, "wss://")):
		s.Transport, s.URL = "ws", url
	case url != "" && typ == "sse":
		s.Transport, s.URL = "sse", url
	case url != "":
		s.Transport, s.URL = "http", url
	default:
		return s, false
	}
	return s, true
}

// mcpFile is where an agent keeps its user-level MCP servers. Tofu reads
// it and never writes it.
func (m *Manager) mcpFile(agent string) string {
	if agent == Claude {
		if m.ClaudeDir != "" {
			return filepath.Join(m.ClaudeDir, ".claude.json")
		}
		return filepath.Join(m.Home, ".claude.json")
	}
	return filepath.Join(m.Home, ".gemini", "config", "mcp_config.json")
}

// servers reads only the mcpServers key: ~/.claude.json holds much more
// that is none of Tofu's business.
func (m *Manager) servers(agent string) (map[string]Server, error) {
	b, err := os.ReadFile(m.mcpFile(agent))
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(strings.TrimSpace(string(b))) == 0) {
		return map[string]Server{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(m.mcpFile(agent)), err)
	}
	out := map[string]Server{}
	for name, j := range f.MCPServers {
		var r raw
		if json.Unmarshal(j, &r) != nil || !validName.MatchString(name) {
			continue
		}
		if s, ok := r.server(); ok {
			out[name] = s
		}
	}
	return out, nil
}

// installServer adds an MCP server with the agent's own command.
func (m *Manager) installServer(ctx context.Context, agent, name string, s *Server, values map[string]string, replace bool) error {
	if s == nil {
		return fmt.Errorf("%w: no server", errs.BadRequest)
	}
	if err := s.check(agent); err != nil {
		return err
	}
	env, headers := map[string]string{}, map[string]string{}
	for _, k := range s.Env {
		v, ok := values[k]
		if !ok {
			return fmt.Errorf("%w: a value for %s is needed", errs.BadRequest, k)
		}
		env[k] = v
	}
	for _, k := range s.Headers {
		v, ok := values[k]
		if !ok {
			return fmt.Errorf("%w: a value for the %s header is needed", errs.BadRequest, k)
		}
		headers[k] = v
	}
	have, err := m.servers(agent)
	if err != nil {
		return err
	}
	if _, ok := have[name]; ok && !replace {
		return fmt.Errorf("%w: %s already has an MCP server named %s", errs.Conflict, agent, name)
	}
	if agent == Claude {
		if _, ok := have[name]; ok {
			if _, err := m.Run(ctx, "claude", []string{"mcp", "remove", "--scope", "user", name}, ""); err != nil {
				return err
			}
		}
		def := map[string]any{"type": s.Transport}
		if s.Transport == "stdio" {
			def["command"], def["args"] = s.Command, s.Args
			if len(env) > 0 {
				def["env"] = env
			}
		} else {
			def["url"] = s.URL
			if len(headers) > 0 {
				def["headers"] = headers
			}
		}
		j, _ := json.Marshal(def)
		// On stdin, so the values are on no command line.
		_, err := m.Run(ctx, "claude", []string{"mcp", "add-json", "--scope", "user", name, "-"}, string(j))
		return err
	}
	if _, ok := have[name]; ok {
		if _, err := m.Run(ctx, "agy", []string{"mcp", "remove", name}, ""); err != nil {
			return err
		}
	}
	args := []string{"mcp", "add"} // flags before the name, as agy wants
	if s.Transport != "stdio" {
		args = append(args, "--type", "http")
	}
	for _, k := range s.Env {
		args = append(args, "--env", k+"="+env[k])
	}
	for _, k := range s.Headers {
		args = append(args, "--header", k+": "+headers[k])
	}
	if s.Transport == "stdio" {
		args = append(args, name, "--", s.Command)
		args = append(args, s.Args...)
	} else {
		args = append(args, name, s.URL)
	}
	_, err = m.Run(ctx, "agy", args, "")
	return err
}

// incompatibleWith returns a human-readable reason if this server cannot be
// installed on the given target agent, or "" if it is compatible.
func (s Server) incompatibleWith(agent string) string {
	switch {
	case s.Transport == "sdk":
		return "built-in SDK MCP server cannot be copied"
	case s.Transport == "sse" && agent == Agy:
		return "agy does not support SSE MCP servers (only stdio and http)"
	case s.Transport == "ws" && agent == Agy:
		return "agy does not support WebSocket MCP servers (only stdio and http)"
	case s.OAuth && agent == Agy:
		return "uses OAuth, which agy mcp add cannot configure"
	case s.OAuth && agent == Claude:
		return "uses OAuth; set it up directly with claude mcp login"
	}
	return ""
}

func (s Server) incompatibleMap() map[string]string {
	var out map[string]string
	for _, a := range Agents {
		if why := s.incompatibleWith(a); why != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[a] = why
		}
	}
	return out
}

// check refuses what neither agent could run or what would read as an
// option.
func (s Server) check(agent string) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", errs.BadRequest, why) }
	if why := s.incompatibleWith(agent); why != "" {
		return bad(why)
	}
	switch s.Transport {
	case "stdio":
		if s.Command == "" || strings.HasPrefix(s.Command, "-") {
			return bad("a stdio server needs a command")
		}
	case "http", "sse":
		if !strings.HasPrefix(s.URL, "https://") && !strings.HasPrefix(s.URL, "http://") {
			return bad("the server's address must be http(s)")
		}
	case "ws":
		if !strings.HasPrefix(s.URL, "wss://") && !strings.HasPrefix(s.URL, "ws://") {
			return bad("a WebSocket server's address must be ws(s)")
		}
	default:
		return bad("unknown transport")
	}
	for _, k := range append(slices.Clone(s.Env), s.Headers...) {
		if k == "" || strings.ContainsAny(k, "=:\r\n\x00 ") {
			return bad("invalid variable or header name")
		}
	}
	return nil
}
