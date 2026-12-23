package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// Local MCP stdio server (DESIGN §17, ADR 0031): exposes 6 ultra-compact tools
// for project memory, executable Task Graph, and async team mailbox (<350 tokens).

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
		"name":        "mem_search",
		"description": "Search persistent project memory (returns compact index to save tokens; call mem_get for full body).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "Search keywords (empty lists recent)"},
				"topic": map[string]any{"type": "string", "description": "Optional topic filter"},
				"full":  map[string]any{"type": "boolean", "description": "Include full bodies (default false)"},
			},
		},
	},
	{
		"name":        "mem_get",
		"description": "Read full details of one project memory by id or topic key.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"ref"},
			"properties": map[string]any{
				"ref": map[string]any{"type": "string", "description": "Memory id (m-...) or topic key (e.g. auth/jwt)"},
			},
		},
	},
	{
		"name":        "mem_save",
		"description": "Save or upsert (when key matches) a concise decision, spec, or contract to project memory.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"title", "body"},
			"properties": map[string]any{
				"topic": map[string]any{"type": "string", "description": "design|arch|contract|asset|bug|general"},
				"key":   map[string]any{"type": "string", "description": "Optional upsert key (e.g. auth/jwt) to update in place"},
				"title": map[string]any{"type": "string"},
				"body":  map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "task_ready",
		"description": "List ready todo tasks (dependencies done), or all tasks.",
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
		"description": "Atomically claim a ready task (todo -> doing).",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"id"},
			"properties": map[string]any{
				"id": map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "task_done",
		"description": "Run Verification Gate (if configured) and mark task done.",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []string{"id"},
			"properties": map[string]any{
				"id":   map[string]any{"type": "string"},
				"note": map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "spec_read",
		"description": "List .tofu/specs/ contracts (omit slug) or read one spec contract in full.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"slug": map[string]any{"type": "string", "description": "Optional spec slug to read in full"},
			},
		},
	},
	{
		"name":        "team_msg",
		"description": "Send an async mailbox message to a role (with body), or read unread inbox (omit body).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"to":   map[string]any{"type": "string", "description": "Target role or 'all'"},
				"body": map[string]any{"type": "string", "description": "Message text; omit to read inbox"},
				"all":  map[string]any{"type": "boolean", "description": "Include already-read inbox messages"},
			},
		},
	},
}

func runMCP(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("tofu mcp: run Tofu's local stdio MCP server (mem_search, mem_save, task_ready, task_claim, task_done, team_msg)")
		return nil
	}
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	tc := teamClient{base: base, id: id, key: key}
	return serveMCP(os.Stdin, os.Stdout, func(name string, raw json.RawMessage) (string, bool) {
		if base == "" || id == "" || key == "" {
			return "tofu mcp tools require a live Tofu session (TOFU_API/TOFU_AGENT_ID/TOFU_TEAM_KEY)", true
		}
		return execMCPTool(tc, name, raw)
	})
}

func serveMCP(in io.Reader, out io.Writer, call func(name string, args json.RawMessage) (string, bool)) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcReq
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcRes{JSONRPC: "2.0", Error: &rpcErr{Code: -32700, Message: "parse error"}})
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
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				res.Error = &rpcErr{Code: -32602, Message: "invalid params"}
			} else {
				text, isErr := call(p.Name, p.Arguments)
				res.Result = map[string]any{
					"content": []map[string]any{{"type": "text", "text": text}},
					"isError": isErr,
				}
			}
		default:
			res.Error = &rpcErr{Code: -32601, Message: "method not found: " + req.Method}
		}
		if err := enc.Encode(res); err != nil {
			return err
		}
	}
	return sc.Err()
}

func execMCPTool(t teamClient, name string, raw json.RawMessage) (string, bool) {
	switch name {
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

	case "task_done":
		var p struct {
			ID   string `json:"id"`
			Note string `json:"note"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" {
			return "id is required", true
		}
		t.timeout = 4 * time.Minute
		var res board.VerifyResult
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(p.ID)+"/done", map[string]string{"note": p.Note}, &res); err != nil {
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

	case "team_msg":
		var p struct {
			To   string `json:"to"`
			Body string `json:"body"`
			All  bool   `json:"all"`
		}
		_ = json.Unmarshal(raw, &p)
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

	default:
		return errors.New("unknown tool: " + name).Error(), true
	}
}
