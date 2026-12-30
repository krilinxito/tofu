package session

import (
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/acp"
)

func TestACPWaitLabel(t *testing.T) {
	for _, c := range []struct {
		u    acp.SessionUpdate
		want string
	}{
		{acp.SessionUpdate{Title: "echo hello", Name: "run_command"}, "echo hello"},
		{acp.SessionUpdate{Name: "run_command"}, "run_command"},
		{acp.SessionUpdate{Title: "mcp"}, "a connected tool"},
		{acp.SessionUpdate{Title: "MCP tool", RawInput: map[string]any{"ServerName": "tofu", "ToolName": "team_wait"}}, "its team’s answer"},
		{acp.SessionUpdate{Title: "mcp", Args: map[string]any{"server": "github", "tool": "list_issues"}}, "list issues (github)"},
		{acp.SessionUpdate{Title: "mcp", Name: "search_docs"}, "search docs"},
		{acp.SessionUpdate{Title: "mcp__tofu__team_ask"}, "handing out a task"},
		{acp.SessionUpdate{Title: "mcp", Name: "mcp__figma__get_file"}, "get file (figma)"},
		{acp.SessionUpdate{Title: "mcp", RawInput: map[string]any{"tool": 3}}, "a connected tool"},
		{acp.SessionUpdate{}, ""},
	} {
		if got := acpWaitLabel(c.u); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.u, got, c.want)
		}
	}
}
