package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Local MCP stdio server (DESIGN §17, ADR 0031, ADR 0036): exposes compact tools
// for project memory, specs, Task Graph, and Orchestra coordination (<600 tokens).

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcRes struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var mcpTools = []map[string]any{
	{
		"name":        "workspace_info",
		"description": "Environment truth: mode, project, self, installed_agents, models, skills, roles.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	},
	{
		"name":        "team_compose",
		"description": "Propose custom team roles (or add roles) with skills & instructions; user confirms.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"roles"},
			"properties": map[string]any{
				"name":             map[string]any{"type": "string"},
				"reason":           map[string]any{"type": "string"},
				"max_review_loops": map[string]any{"type": "integer"},
				"roles": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type":     "object",
						"required": []string{"role"},
						"properties": map[string]any{
							"role":         map[string]any{"type": "string"},
							"kind":         map[string]any{"type": "string"},
							"model":        map[string]any{"type": "string"},
							"effort":       map[string]any{"type": "string"},
							"mode":         map[string]any{"type": "string"},
							"device":       map[string]any{"type": "string"},
							"owns":         map[string]any{"type": "string"},
							"worktree":     map[string]any{"type": "boolean"},
							"skills":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"fresh":        map[string]any{"type": "boolean"},
							"note":         map[string]any{"type": "string"},
							"instructions": map[string]any{"type": "string"},
						},
					},
				},
			},
		},
	},
	{
		"name":        "mem_search",
		"description": "Search project memory (compact index).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string"},
				"topic": map[string]any{"type": "string"},
				"full":  map[string]any{"type": "boolean"},
			},
		},
	},
	{
		"name":        "mem_get",
		"description": "Read one memory by id or key.",
		"inputSchema": map[string]any{
			"type":       "object",
			"required":   []string{"ref"},
			"properties": map[string]any{"ref": map[string]any{"type": "string"}},
		},
	},
	{
		"name":        "mem_save",
		"description": "Save or upsert (by key) a project memory.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"title", "body"},
			"properties": map[string]any{
				"topic": map[string]any{"type": "string"},
				"key":   map[string]any{"type": "string"},
				"title": map[string]any{"type": "string"},
				"body":  map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "task_ready",
		"description": "List ready todo tasks (or all).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"role": map[string]any{"type": "string"},
				"all":  map[string]any{"type": "boolean"},
			},
		},
	},
	{
		"name":        "task_claim",
		"description": "Claim a ready task.",
		"inputSchema": map[string]any{
			"type":       "object",
			"required":   []string{"id"},
			"properties": map[string]any{"id": map[string]any{"type": "string"}},
		},
	},
	{
		"name":        "task_done",
		"description": "Verify and mark task done.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"id"},
			"properties": map[string]any{
				"id":         map[string]any{"type": "string"},
				"note":       map[string]any{"type": "string"},
				"no_changes": map[string]any{"type": "boolean", "description": "the task needed no file changes"},
			},
		},
	},
	{
		"name":        "task_block",
		"description": "Mark a task blocked, with the reason.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"id", "reason"},
			"properties": map[string]any{
				"id":     map[string]any{"type": "string"},
				"reason": map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "spec_read",
		"description": "List specs or read one by slug.",
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"slug": map[string]any{"type": "string"}},
		},
	},
	{
		"name":        "spec_write",
		"description": "Create or update a spec (status draft|approved|done); omitted fields stay.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"slug"},
			"properties": map[string]any{
				"slug":   map[string]any{"type": "string"},
				"title":  map[string]any{"type": "string"},
				"status": map[string]any{"type": "string"},
				"body":   map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "project_check",
		"description": "Run deterministic .tofu/checks/ scripts at 0 tokens (optional single name).",
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"name": map[string]any{"type": "string"}},
		},
	},
	{
		"name":        "team_msg",
		"description": "Send mailbox msg (body) or read inbox.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"to":   map[string]any{"type": "string"},
				"body": map[string]any{"type": "string"},
				"all":  map[string]any{"type": "boolean"},
			},
		},
	},
	{
		"name":        "team_status",
		"description": "Team roles, agents, context %, notes, handoffs.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	},
	{
		"name":        "team_ask",
		"description": "Delegate a task to a role or agent.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"to", "text"},
			"properties": map[string]any{
				"to":       map[string]any{"type": "string"},
				"text":     map[string]any{"type": "string"},
				"fresh":    map[string]any{"type": "boolean"},
				"continue": map[string]any{"type": "boolean"},
				"worktree": map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "team_wait",
		"description": "Wait for handoff id(s) and return results.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"ids"},
			"properties": map[string]any{
				"ids":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"any":     map[string]any{"type": "boolean"},
				"timeout": map[string]any{"type": "integer"},
				"full":    map[string]any{"type": "boolean"},
			},
		},
	},
	{
		"name":        "team_diff",
		"description": "Worker's diff (handoff, agent or worktree): summary, or full.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"target": map[string]any{"type": "string"},
				"path":   map[string]any{"type": "string"},
				"full":   map[string]any{"type": "boolean"},
			},
		},
	},
	{
		"name":        "team_merge",
		"description": "Lead: run checks, merge a worker's branch.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"target"},
			"properties": map[string]any{
				"target": map[string]any{"type": "string"},
				"remove": map[string]any{"type": "boolean"},
			},
		},
	},
	{
		"name":        "team_note",
		"description": "Pin (text) or remove (remove_id) a board note.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":      map[string]any{"type": "string"},
				"remove_id": map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "team_role",
		"description": "List, read, save, or delete .tofu/roles/*.md roles.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"slug":         map[string]any{"type": "string"},
				"kind":         map[string]any{"type": "string"},
				"model":        map[string]any{"type": "string"},
				"effort":       map[string]any{"type": "string"},
				"mode":         map[string]any{"type": "string"},
				"owns":         map[string]any{"type": "string"},
				"skills":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"worktree":     map[string]any{"type": "boolean"},
				"fresh":        map[string]any{"type": "boolean"},
				"native_agent": map[string]any{"type": "boolean"},
				"note":         map[string]any{"type": "string"},
				"body":         map[string]any{"type": "string"},
				"delete":       map[string]any{"type": "boolean"},
			},
		},
	},
}

func runMCP(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("tofu mcp: run Tofu's local stdio MCP server (mem_*, spec_read, task_*, team_*)")
		return nil
	}
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	tc := teamClient{base: base, id: id, key: key}
	return serveMCP(os.Stdin, os.Stdout, func(name string, raw json.RawMessage, conversation string) (string, bool) {
		if base == "" || (id == "" && conversation == "") || key == "" {
			return "tofu mcp tools require a live Tofu session (TOFU_API/TOFU_AGENT_ID/TOFU_TEAM_KEY)", true
		}
		tc := tc
		if id == "" {
			tc.conversation = conversation
		}
		return execMCPTool(tc, name, raw)
	})
}

func serveMCP(in io.Reader, out io.Writer, call func(name string, args json.RawMessage, conversation string) (string, bool)) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var mu sync.Mutex // guards out
	enc := json.NewEncoder(out)
	reply := func(res rpcRes) error {
		mu.Lock()
		defer mu.Unlock()
		return enc.Encode(res)
	}
	var calls sync.WaitGroup
	defer calls.Wait()
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcReq
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = reply(rpcRes{JSONRPC: "2.0", Error: &rpcErr{Code: -32700, Message: "parse error"}})
			continue
		}
		// Notifications have no id and expect no reply.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		res := rpcRes{JSONRPC: "2.0", ID: req.ID}
		switch req.Method {
		case "initialize":
			res.Result = map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "tofu", "version": Version},
			}
		case "ping":
			res.Result = map[string]any{}
		case "tools/list":
			res.Result = map[string]any{"tools": mcpTools}
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
				Meta      struct {
					Conversation string `json:"ai.opencode/sessionID"`
				} `json:"_meta"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				res.Error = &rpcErr{Code: -32602, Message: "invalid params"}
			} else {
				run := func() rpcRes {
					text, isErr := call(p.Name, p.Arguments, p.Meta.Conversation)
					res.Result = map[string]any{
						"content": []map[string]any{{"type": "text", "text": text}},
						"isError": isErr,
					}
					return res
				}
				// Agents that share this server must not wait for each other:
				// one may be in team_wait for the other (ADR 0051).
				if p.Meta.Conversation != "" {
					calls.Go(func() { _ = reply(run()) })
					continue
				}
				res = run()
			}
		default:
			res.Error = &rpcErr{Code: -32601, Message: "method not found: " + req.Method}
		}
		if err := reply(res); err != nil {
			return err
		}
	}
	return sc.Err()
}

func execMCPTool(t teamClient, name string, raw json.RawMessage) (string, bool) {
	switch name {
	case "workspace_info":
		var info map[string]any
		if err := t.do("GET", "/internal/workspace", nil, &info); err != nil {
			return err.Error(), true
		}
		b, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			return err.Error(), true
		}
		return string(b), false

	case "team_compose":
		var p struct {
			Name           string                `json:"name"`
			Reason         string                `json:"reason"`
			Roles          []session.ComposeRole `json:"roles"`
			MaxReviewLoops *int                  `json:"max_review_loops"`
			Timeout        int                   `json:"timeout"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || len(p.Roles) == 0 {
			return "roles (non-empty array with role names) is required", true
		}
		secs := p.Timeout
		if secs <= 0 {
			secs = 300
		}
		if secs > 540 {
			secs = 540
		}
		p.Timeout = secs
		t.timeout = time.Duration(secs+30) * time.Second
		var res session.StartTeamResult
		if err := t.do("POST", "/internal/team/compose", p, &res); err != nil {
			return err.Error(), true
		}
		switch res.State {
		case session.TeamReqApproved:
			var roles []string
			for _, m := range res.Team.Members {
				if m.Role != store.Orchestrator {
					spec := m.Kind
					if m.Model != "" {
						spec += " " + m.Model
					}
					roles = append(roles, fmt.Sprintf("%s (%s)", m.Role, spec))
				}
			}
			return fmt.Sprintf("Team approved and active (%s). You are now orchestrator. Roles: %s. Delegate with team_ask and collect with team_wait.", res.Blueprint, strings.Join(roles, ", ")), false
		case session.TeamReqRefused:
			return "The user declined the team proposal. Continue in your current mode.", false
		default:
			return "Team proposal was canceled or timed out before approval.", false
		}

	case "mem_search":
		var p struct {
			Query string `json:"query"`
			Topic string `json:"topic"`
			Full  bool   `json:"full"`
		}
		_ = json.Unmarshal(raw, &p)
		q := url.Values{}
		if p.Query != "" {
			q.Set("q", p.Query)
		}
		if p.Topic != "" {
			q.Set("topic", p.Topic)
		}
		var res struct {
			Memories []store.Memory `json:"memories"`
		}
		path := "/internal/mem"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		if err := t.do("GET", path, nil, &res); err != nil {
			return err.Error(), true
		}
		if len(res.Memories) == 0 {
			return "No matching memories.", false
		}
		var b strings.Builder
		for _, m := range res.Memories {
			if p.Full {
				fmt.Fprintf(&b, "[%s] (%s) %s\n  %s\n", m.ID, formatMemMeta(m), m.Title, m.Body)
			} else {
				fmt.Fprintf(&b, "[%s] (%s) %s\n", m.ID, formatMemMeta(m), m.Title)
			}
		}
		if !p.Full {
			b.WriteString("Use mem_get(ref) for full body.")
		}
		return strings.TrimSpace(b.String()), false

	case "mem_get":
		var p struct {
			Ref string `json:"ref"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.Ref) == "" {
			return "ref (id or key) is required", true
		}
		var m store.Memory
		if err := t.do("GET", "/internal/mem/"+url.PathEscape(p.Ref), nil, &m); err != nil {
			return err.Error(), true
		}
		return fmt.Sprintf("[%s] (%s) %s\n%s", m.ID, formatMemMeta(m), m.Title, m.Body), false

	case "mem_save":
		var p struct {
			Topic string `json:"topic"`
			Key   string `json:"key"`
			Title string `json:"title"`
			Body  string `json:"body"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return err.Error(), true
		}
		var m store.Memory
		if err := t.do("POST", "/internal/mem", p, &m); err != nil {
			return err.Error(), true
		}
		return fmt.Sprintf("Saved %s (%s): %s", m.ID, formatMemMeta(m), m.Title), false

	case "task_ready":
		var p struct {
			Role string `json:"role"`
			All  bool   `json:"all"`
		}
		_ = json.Unmarshal(raw, &p)
		q := url.Values{}
		if !p.All {
			q.Set("ready", "1")
		}
		if p.Role != "" {
			q.Set("role", p.Role)
		}
		var res struct {
			Tasks []board.Card `json:"tasks"`
		}
		if err := t.do("GET", "/internal/tasks?"+q.Encode(), nil, &res); err != nil {
			return err.Error(), true
		}
		if len(res.Tasks) == 0 {
			return "No tasks.", false
		}
		var b strings.Builder
		for _, c := range res.Tasks {
			fmt.Fprintf(&b, "[%s] (%s) %s\n", c.ID, c.Status, c.Title)
		}
		return strings.TrimSpace(b.String()), false

	case "task_claim":
		var p struct{ ID string }
		if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" {
			return "id is required", true
		}
		var c board.Card
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(p.ID)+"/claim", nil, &c); err != nil {
			return err.Error(), true
		}
		out := fmt.Sprintf("Claimed %s: %s", c.ID, c.Title)
		if c.Body != "" {
			out += "\n" + c.Body
		}
		if c.VerifyCmd != "" {
			out += "\nVerify: " + c.VerifyCmd
		}
		return out, false

	case "task_block":
		var p struct{ ID, Reason string }
		if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" || p.Reason == "" {
			return "id and reason are required", true
		}
		var c board.Card
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(p.ID)+"/block", map[string]string{"reason": p.Reason}, &c); err != nil {
			return err.Error(), true
		}
		return fmt.Sprintf("Task %s marked blocked.", c.ID), false

	case "task_done":
		var p struct {
			ID        string `json:"id"`
			Note      string `json:"note"`
			NoChanges bool   `json:"no_changes"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" {
			return "id is required", true
		}
		t.timeout = 4 * time.Minute
		var res board.VerifyResult
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(p.ID)+"/done", map[string]any{"note": p.Note, "no_changes": p.NoChanges}, &res); err != nil {
			return err.Error(), true
		}
		if res.Passed {
			var b strings.Builder
			fmt.Fprintf(&b, "PASS — task %s marked done.", res.Card.ID)
			if res.Gate != nil {
				if sum := res.Gate.Summary(); sum != "" {
					fmt.Fprintf(&b, "\nDiff: %s", sum)
				}
				for _, w := range res.Gate.Warnings {
					fmt.Fprintf(&b, "\nWarning: %s", w)
				}
			}
			return b.String(), false
		}
		return fmt.Sprintf("VERIFY FAILED (%s) attempt %d/%d:\n%s", res.Command, res.Attempts, res.MaxAttempts, res.Tail), true

	case "spec_read":
		var p struct {
			Slug string `json:"slug"`
		}
		_ = json.Unmarshal(raw, &p)
		if strings.TrimSpace(p.Slug) != "" {
			var s board.Spec
			if err := t.do("GET", "/internal/specs/"+url.PathEscape(p.Slug), nil, &s); err != nil {
				return err.Error(), true
			}
			return fmt.Sprintf("# %s [%s] (%s)\n\n%s", s.Title, s.Slug, s.Status, s.Body), false
		}
		var res struct {
			Specs []board.Spec `json:"specs"`
		}
		if err := t.do("GET", "/internal/specs", nil, &res); err != nil {
			return err.Error(), true
		}
		if len(res.Specs) == 0 {
			return "No specs in .tofu/specs/.", false
		}
		var b strings.Builder
		for _, s := range res.Specs {
			fmt.Fprintf(&b, "[%s] (%s) %s\n", s.Slug, s.Status, s.Title)
		}
		b.WriteString("Call spec_read(slug) for the full contract.")
		return strings.TrimSpace(b.String()), false

	case "spec_write":
		var p struct {
			Slug   string `json:"slug"`
			Title  string `json:"title"`
			Status string `json:"status"`
			Body   string `json:"body"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.Slug) == "" {
			return "slug is required", true
		}
		var s board.Spec
		if err := t.do("PUT", "/internal/specs/"+url.PathEscape(strings.TrimSpace(p.Slug)), map[string]string{
			"title": p.Title, "status": p.Status, "body": p.Body,
		}, &s); err != nil {
			return err.Error(), true
		}
		return fmt.Sprintf("Saved spec .tofu/specs/%s.md (%s): %s", s.Slug, s.Status, s.Title), false

	case "team_diff":
		var p struct {
			Target string `json:"target"`
			Path   string `json:"path"`
			Full   bool   `json:"full"`
		}
		_ = json.Unmarshal(raw, &p)
		q := url.Values{}
		if p.Target != "" {
			q.Set("target", p.Target)
		}
		if p.Path != "" {
			q.Set("path", p.Path)
		}
		var res project.DiffResult
		if err := t.do("GET", "/internal/team/diff?"+q.Encode(), nil, &res); err != nil {
			return err.Error(), true
		}
		var b bytes.Buffer
		printDiff(&b, res, p.Full || p.Path != "")
		return strings.TrimSpace(b.String()), false

	case "team_merge":
		var p struct {
			Target string `json:"target"`
			Remove bool   `json:"remove"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.Target) == "" {
			return "target is required", true
		}
		t.timeout = checksTimeout
		var res project.MergeResult
		if err := t.do("POST", "/internal/team/merge", map[string]any{"target": strings.TrimSpace(p.Target), "remove": p.Remove}, &res); err != nil {
			return err.Error(), true
		}
		return strings.TrimSpace(fmt.Sprintf("Merged %s into %s.\n%s", res.Branch, res.Into, res.Summary)), false

	case "team_msg":
		var p struct {
			To   string `json:"to"`
			Body string `json:"body"`
			Text string `json:"text"` // what team_ask and team_note call it
			All  bool   `json:"all"`
		}
		_ = json.Unmarshal(raw, &p)
		if strings.TrimSpace(p.Body) == "" {
			p.Body = p.Text
		}
		if strings.TrimSpace(p.Body) == "" && strings.TrimSpace(p.To) != "" {
			return "nothing was sent: body is required with to (leave both out to read your inbox)", true
		}
		if strings.TrimSpace(p.Body) != "" {
			var m store.TeamMessage
			if err := t.do("POST", "/internal/team/msg", map[string]string{"to": p.To, "body": p.Body}, &m); err != nil {
				return err.Error(), true
			}
			return fmt.Sprintf("Sent %s to %s.", m.ID, m.To), false
		}
		var res struct {
			Role     string              `json:"role"`
			Messages []store.TeamMessage `json:"messages"`
		}
		path := "/internal/team/inbox"
		if p.All {
			path += "?all=1"
		}
		if err := t.do("GET", path, nil, &res); err != nil {
			return err.Error(), true
		}
		if len(res.Messages) == 0 {
			return fmt.Sprintf("No messages for %s.", res.Role), false
		}
		var b strings.Builder
		for _, m := range res.Messages {
			fmt.Fprintf(&b, "[%s] %s -> %s: %s\n", m.ID, m.From, m.To, m.Body)
		}
		return strings.TrimSpace(b.String()), false

	case "team_status":
		var v session.TeamView
		if err := t.do("GET", "/internal/team", nil, &v); err != nil {
			return err.Error(), true
		}
		var b bytes.Buffer
		printTeam(&b, v)
		return strings.TrimSpace(b.String()), false

	case "team_ask":
		var p struct {
			To       string `json:"to"`
			Text     string `json:"text"`
			Fresh    bool   `json:"fresh"`
			Continue bool   `json:"continue"`
			Worktree string `json:"worktree"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.To) == "" || strings.TrimSpace(p.Text) == "" {
			return "to and text are required", true
		}
		body := map[string]any{
			"to":       strings.TrimSpace(p.To),
			"text":     p.Text,
			"fresh":    p.Fresh,
			"worktree": strings.TrimSpace(p.Worktree),
		}
		if p.Continue {
			body["continue"] = true
		}
		var h session.Handoff
		if err := t.do("POST", "/internal/team/ask", body, &h); err != nil {
			return err.Error(), true
		}
		var extra []string
		if h.Worktree != "" {
			if h.Branch != "" {
				extra = append(extra, "branch "+h.Branch)
			} else {
				extra = append(extra, "worktree "+h.Worktree)
			}
		}
		if h.Fresh {
			extra = append(extra, "fresh")
		}
		suffix := ""
		if len(extra) > 0 {
			suffix = " (" + strings.Join(extra, ", ") + ")"
		}
		out := fmt.Sprintf("%s: %s, task for %s%s", h.ID, h.State, h.Role, suffix)
		if h.State == session.HandApproval {
			if h.Reason == session.ReasonReviewCap {
				out += "\nReview loop cap reached (review_cap): waiting for user approval (approve another round or merge). Call team_wait to follow it."
			} else {
				out += "\nWaiting for user approval. Call team_wait to follow it."
			}
		} else if h.State == session.HandPaused {
			out += "\nTeam is paused by the user. Call team_wait to hold until resume."
		}
		return out, false

	case "team_wait":
		var p struct {
			IDs     []string `json:"ids"`
			Any     bool     `json:"any"`
			Timeout int      `json:"timeout"`
			Full    bool     `json:"full"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || len(p.IDs) == 0 {
			return "ids (non-empty array) is required", true
		}
		secs := p.Timeout
		if secs <= 0 {
			secs = 300
		}
		if secs > 540 {
			secs = 540
		}
		t.timeout = time.Duration(secs+30) * time.Second
		var b bytes.Buffer
		if len(p.IDs) == 1 && !p.Any {
			var res struct {
				Handoff session.Handoff
				Reply   string
			}
			q := url.Values{"id": {p.IDs[0]}, "timeout": {strconv.Itoa(secs)}}
			if err := t.do("GET", "/internal/team/wait?"+q.Encode(), nil, &res); err != nil {
				return err.Error(), true
			}
			printWait(&b, res.Handoff, res.Reply, p.Full)
			return strings.TrimSpace(b.String()), false
		}
		var res struct {
			Results []session.WaitResult `json:"results"`
		}
		q := url.Values{"ids": {strings.Join(p.IDs, ",")}, "timeout": {strconv.Itoa(secs)}}
		if p.Any {
			q.Set("any", "1")
		}
		if err := t.do("GET", "/internal/team/wait?"+q.Encode(), nil, &res); err != nil {
			return err.Error(), true
		}
		for i, r := range res.Results {
			if i > 0 {
				fmt.Fprintln(&b, "\n---")
			}
			printWait(&b, r.Handoff, r.Reply, p.Full)
		}
		return strings.TrimSpace(b.String()), false

	case "team_note":
		var p struct {
			Text     string `json:"text"`
			RemoveID string `json:"remove_id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return err.Error(), true
		}
		if id := strings.TrimSpace(p.RemoveID); id != "" {
			if err := t.do("DELETE", "/internal/team/note/"+url.PathEscape(id), nil, nil); err != nil {
				return err.Error(), true
			}
			return fmt.Sprintf("Removed note %s.", id), false
		}
		text := strings.TrimSpace(p.Text)
		if text == "" {
			return "text or remove_id is required", true
		}
		var n struct {
			ID   string `json:"id"`
			By   string `json:"by"`
			Text string `json:"text"`
		}
		if err := t.do("POST", "/internal/team/note", map[string]string{"text": text}, &n); err != nil {
			return err.Error(), true
		}
		return fmt.Sprintf("%s: pinned by %s", n.ID, n.By), false

	case "team_role":
		var p struct {
			Slug        string   `json:"slug"`
			Kind        string   `json:"kind"`
			Model       string   `json:"model"`
			Effort      string   `json:"effort"`
			Mode        string   `json:"mode"`
			Owns        string   `json:"owns"`
			Skills      []string `json:"skills"`
			Worktree    bool     `json:"worktree"`
			Fresh       bool     `json:"fresh"`
			NativeAgent bool     `json:"native_agent"`
			Note        string   `json:"note"`
			Body        string   `json:"body"`
			Delete      bool     `json:"delete"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return err.Error(), true
		}
		slug := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(p.Slug)), "@")
		if slug == "" {
			var res struct {
				Roles []board.RoleFile `json:"roles"`
			}
			if err := t.do("GET", "/internal/roles", nil, &res); err != nil {
				return err.Error(), true
			}
			if len(res.Roles) == 0 {
				return "No roles in .tofu/roles/.", false
			}
			var b strings.Builder
			for _, rf := range res.Roles {
				var meta []string
				if rf.Kind != "" {
					meta = append(meta, rf.Kind)
				}
				if rf.Model != "" {
					meta = append(meta, rf.Model)
				}
				if rf.Effort != "" {
					meta = append(meta, rf.Effort)
				}
				if rf.Mode != "" {
					meta = append(meta, rf.Mode)
				}
				fmt.Fprintf(&b, "@%s (%s)", rf.Slug, strings.Join(meta, " "))
				if rf.Note != "" {
					fmt.Fprintf(&b, " — %s", rf.Note)
				}
				b.WriteByte('\n')
			}
			return strings.TrimSpace(b.String()), false
		}
		if p.Delete {
			if err := t.do("DELETE", "/internal/roles/"+url.PathEscape(slug), nil, nil); err != nil {
				return err.Error(), true
			}
			return fmt.Sprintf("Deleted role @%s (.tofu/roles/%s.md).", slug, slug), false
		}
		isWrite := p.Kind != "" || p.Model != "" || p.Effort != "" || p.Mode != "" ||
			p.Owns != "" || len(p.Skills) > 0 || p.Worktree || p.Fresh || p.NativeAgent ||
			p.Note != "" || p.Body != ""
		if isWrite {
			rf := board.RoleFile{
				Slug:        slug,
				Kind:        strings.TrimSpace(p.Kind),
				Model:       strings.TrimSpace(p.Model),
				Effort:      strings.TrimSpace(p.Effort),
				Mode:        strings.TrimSpace(p.Mode),
				Owns:        strings.TrimSpace(p.Owns),
				Skills:      p.Skills,
				Worktree:    p.Worktree,
				Fresh:       p.Fresh,
				NativeAgent: p.NativeAgent,
				Note:        strings.TrimSpace(p.Note),
				Body:        p.Body,
			}
			var saved board.RoleFile
			if err := t.do("PUT", "/internal/roles/"+url.PathEscape(slug), rf, &saved); err != nil {
				return err.Error(), true
			}
			return fmt.Sprintf("Saved role @%s (.tofu/roles/%s.md): %s %s %s %s",
				saved.Slug, saved.Slug, saved.Kind, saved.Model, saved.Effort, saved.Mode), false
		}
		var rf board.RoleFile
		if err := t.do("GET", "/internal/roles/"+url.PathEscape(slug), nil, &rf); err != nil {
			return err.Error(), true
		}
		var b strings.Builder
		fmt.Fprintf(&b, "@%s (.tofu/roles/%s.md)\nkind=%s model=%s effort=%s mode=%s",
			rf.Slug, rf.Slug, rf.Kind, rf.Model, rf.Effort, rf.Mode)
		if rf.Owns != "" {
			fmt.Fprintf(&b, " owns=%s", rf.Owns)
		}
		if rf.Worktree {
			b.WriteString(" worktree=true")
		}
		if len(rf.Skills) > 0 {
			fmt.Fprintf(&b, " skills=%s", strings.Join(rf.Skills, ","))
		}
		if rf.Note != "" {
			fmt.Fprintf(&b, "\n%s", rf.Note)
		}
		if rf.Body != "" {
			fmt.Fprintf(&b, "\n\n%s", rf.Body)
		}
		return strings.TrimSpace(b.String()), false

	case "project_check":
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &p)
		t.timeout = 5 * time.Minute
		var rep board.CheckSuiteReport
		if err := t.do("POST", "/internal/checks/run", map[string]string{"name": strings.TrimSpace(p.Name)}, &rep); err != nil {
			return err.Error(), true
		}
		if len(rep.Checks) == 0 {
			return "No scripts in .tofu/checks/.", false
		}
		var b strings.Builder
		for _, c := range rep.Checks {
			st := "PASS"
			if !c.Passed {
				st = fmt.Sprintf("FAIL(exit %d)", c.ExitCode)
			}
			fmt.Fprintf(&b, "[%s] %s (%dms)\n", st, c.Name, c.DurationMs)
			if !c.Passed && c.Tail != "" {
				fmt.Fprintf(&b, "%s\n", c.Tail)
			}
		}
		return strings.TrimSpace(b.String()), !rep.Passed

	default:
		return errors.New("unknown tool: " + name).Error(), true
	}
}
