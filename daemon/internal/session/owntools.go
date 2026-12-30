package session

import (
	"context"
	"regexp"

	"github.com/krilinxito/tofu/daemon/internal/acp"
)

// Tofu's own MCP tools a Factory session may use without asking (ADR 0047):
// nobody is there to answer. The value says whether the tool can run commands
// (a card's check) or hand out work; those need mode "auto", where the agent
// may run commands by itself anyway. team_compose and team_role still ask:
// they change who works on the project.
var factoryTools = map[string]bool{
	"workspace_info": false, "spec_read": false, "spec_write": false,
	"mem_search": false, "mem_get": false, "mem_save": false,
	"task_ready": false, "task_claim": false, "task_block": false,
	"team_status": false, "team_wait": false, "team_note": false, "team_msg": false, "team_diff": false,
	"task_done": true, "project_check": true, "team_ask": true, "team_merge": true,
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
	if _, known := factoryTools[tool]; !known || !ownServer.MatchString(server) {
		return ""
	}
	return tool
}

// ownToolAllowed reports whether to allow a permission request by itself.
func (s *acpSession) ownToolAllowed(req acp.RequestPermissionParams) bool {
	tool := ownTool(req)
	if tool == "" {
		return false
	}
	bg := context.Background()
	x, err := s.reg.d.Store.GetSession(bg, s.sessionID)
	if err != nil || x.Factory == nil || !x.Factory.Enabled {
		return false
	}
	if !factoryTools[tool] {
		return true
	}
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
