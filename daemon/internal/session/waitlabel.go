package session

import (
	"regexp"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/acp"
)

// What an ACP agent waits for, in words. Agents title a call to a connected
// (MCP) tool as they like, some with only "mcp", which tells the user nothing:
// then the tool's name comes from the call's input, when it has one.

var (
	bareMCP = regexp.MustCompile(`(?i)^(call[ _-]?)?mcp([ _-]?tool)?([ _-]?call)?$`)
	fullMCP = regexp.MustCompile(`^mcp__(.+?)__(.+)$`) // mcp__server__tool
)

// tofuTools says what Tofu's own tools wait for.
var tofuTools = map[string]string{
	"team_wait":    "its team’s answer",
	"team_ask":     "handing out a task",
	"team_compose": "setting up a team",
}

func acpWaitLabel(u acp.SessionUpdate) string {
	label := strings.TrimSpace(u.Title)
	if label == "" {
		label = strings.TrimSpace(u.Name)
	}
	server, tool := "", ""
	for _, s := range []string{label, strings.TrimSpace(u.Name)} {
		if m := fullMCP.FindStringSubmatch(s); m != nil {
			server, tool = m[1], m[2]
			break
		}
	}
	if tool == "" && bareMCP.MatchString(label) {
		server, tool = mcpCall(u.RawInput)
		if tool == "" {
			server, tool = mcpCall(u.Args)
		}
		if tool == "" && u.Name != "" && !bareMCP.MatchString(u.Name) {
			tool = u.Name
		}
		if tool == "" {
			return "a connected tool"
		}
	}
	if tool == "" {
		tool = label // maybe one of Tofu's, by its plain name
	}
	if s, ok := tofuTools[tool]; ok && (server == "" || server == "tofu") {
		return s
	}
	if tool == label {
		return label
	}
	words := strings.ReplaceAll(tool, "_", " ")
	if server != "" {
		return words + " (" + server + ")"
	}
	return words
}

// mcpCall finds the server and tool names in a call's input; agents spell the
// keys their own way.
func mcpCall(in map[string]any) (server, tool string) {
	for k, v := range in {
		s, ok := v.(string)
		if !ok {
			continue
		}
		switch strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(k)) {
		case "servername", "server", "mcpserver":
			server = s
		case "toolname", "tool", "mcptool":
			tool = s
		}
	}
	if m := fullMCP.FindStringSubmatch(tool); m != nil {
		return m[1], m[2]
	}
	return server, tool
}
