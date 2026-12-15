package ext

import (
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
	Transport string   `json:"transport"` // stdio | http | sse
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
	Env       []string `json:"env,omitempty"`
	Headers   []string `json:"headers,omitempty"`
}

func (s Server) summary() string {
	if s.Transport == "stdio" {
		return strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
	}
	return s.URL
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
}

func names(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (r raw) server() (Server, bool) {
	s := Server{Command: r.Command, Args: r.Args, Env: names(r.Env), Headers: names(r.Headers)}
	url := r.URL
	if url == "" {
		url = r.ServerURL
	}
	if url == "" {
		url = r.HTTPURL
	}
	switch {
	case r.Command != "":
		s.Transport = "stdio"
	case url != "" && r.Type == "sse":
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

// check refuses what neither agent could run or what would read as an
// option.
func (s Server) check(agent string) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", errs.BadRequest, why) }
	switch s.Transport {
	case "stdio":
		if s.Command == "" || strings.HasPrefix(s.Command, "-") {
			return bad("a stdio server needs a command")
		}
	case "http", "sse":
		if !strings.HasPrefix(s.URL, "https://") && !strings.HasPrefix(s.URL, "http://") {
			return bad("the server's address must be http(s)")
		}
		if s.Transport == "sse" && agent == Agy {
			return bad("agy has no SSE servers")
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
