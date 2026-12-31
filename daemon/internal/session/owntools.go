package session

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/acp"
)

// Tofu's own MCP tools, which agents use without asking (ADR 0050). The value
// says whether a tool runs the project's scripts or writes its role files:
// those need mode "auto", where the agent may do that by itself anyway.
// team_compose is always allowed because Tofu asks with its own card.
var ownTools = map[string]bool{
	"workspace_info": false, "spec_read": false, "spec_write": false,
	"mem_search": false, "mem_get": false, "mem_save": false,
	"task_ready": false, "task_claim": false, "task_block": false,
	"team_status": false, "team_wait": false, "team_note": false, "team_msg": false, "team_diff": false,
	"team_ask": false, "team_compose": false,
	"task_done": true, "project_check": true, "team_merge": true, "team_role": true,
}

// The same for the CLI, which Claude can also use from its shell.
var (
	ownCommands     = []string{"spec", "mem", "usage", "team ask", "team wait", "team msg", "team inbox", "team note", "team diff"}
	ownCommandsAuto = []string{"tasks", "check", "team merge", "team verify"}
)

// claudeAllowed is Claude's own flag that allows them, by the mode it starts in.
func claudeAllowed(mode string) string {
	var rules []string
	for tool, auto := range ownTools {
		if !auto || mode == "auto" {
			rules = append(rules, "mcp__tofu__"+tool)
		}
	}
	slices.Sort(rules)
	cmds := ownCommands
	if mode == "auto" {
		cmds = slices.Concat(cmds, ownCommandsAuto)
	}
	for _, c := range cmds {
		rules = append(rules, "Bash(tofu "+c+":*)")
	}
	return " --allowedTools='" + strings.Join(rules, ",") + "'"
}

// agy adds a suffix to the server Tofu gives a session.
var ownServer = regexp.MustCompile(`^tofu(_[0-9a-f]{8})?$`)

// ownTool is the Tofu MCP tool a permission is about, "" for anything else.
func ownTool(req acp.RequestPermissionParams) string {
	if n := req.ToolCall.Name; n != "" && n != "call_mcp_tool" {
		return ""
	}
	in := req.ToolCall.RawInput
	if len(in) == 0 {
		in = req.ToolCall.Args
	}
	server, _ := in["ServerName"].(string)
	tool, _ := in["ToolName"].(string)
	if _, known := ownTools[tool]; !known || !ownServer.MatchString(server) {
		return ""
	}
	return tool
}

// freeTools are the ones allowed in every mode.
func freeTools() []string {
	var out []string
	for tool, auto := range ownTools {
		if !auto {
			out = append(out, tool)
		}
	}
	slices.Sort(out)
	return out
}

// ownToolAllowed reports whether to allow a permission request by itself.
func (s *acpSession) ownToolAllowed(req acp.RequestPermissionParams) bool {
	tool := ownTool(req)
	if tool == "" {
		return false
	}
	if !ownTools[tool] {
		return true
	}
	bg := context.Background()
	a, err := s.reg.d.Store.GetAgent(bg, s.agentID)
	return err == nil && s.reg.modeOf(bg, a) == "auto"
}

// allowOnce is the option that allows this one request, "" if there is none.
func allowOnce(opts []acp.PermissionOption) string {
	for _, o := range opts {
		if o.Kind == "allow_once" {
			return o.OptionID
		}
	}
	return ""
}
