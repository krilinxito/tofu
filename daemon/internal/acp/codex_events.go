package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// codexItem is one thing Codex did or is about to do in a turn.
type codexItem struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	Text    string `json:"text"`
	Command string `json:"command"`
	Output  string `json:"aggregatedOutput"`
	Changes []struct {
		Path string `json:"path"`
		Kind struct {
			Type string `json:"type"`
		} `json:"kind"`
		Diff string `json:"diff"`
	} `json:"changes"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    *struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Query  string `json:"query"`
	Prompt string `json:"prompt"`
}

type codexTokens struct {
	Total      int64 `json:"totalTokens"`
	Input      int64 `json:"inputTokens"` // with the cached ones
	Cached     int64 `json:"cachedInputTokens"`
	CacheWrite int64 `json:"cacheWriteInputTokens"`
	Output     int64 `json:"outputTokens"`
}

func (t codexTokens) usage() *TurnUsage {
	return &TurnUsage{
		InputTokens:       max(0, t.Input-t.Cached-t.CacheWrite),
		OutputTokens:      t.Output,
		CachedReadTokens:  t.Cached,
		CachedWriteTokens: t.CacheWrite,
	}
}

type codexEvent struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
	Delta    string `json:"delta"`
	ItemID   string `json:"itemId"`
	Item     codexItem
	Turn     struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"turn"`
	Plan []struct {
		Step   string `json:"step"`
		Status string `json:"status"`
	} `json:"plan"`
	Usage struct {
		Total  codexTokens `json:"total"`
		Last   codexTokens `json:"last"`
		Window int64       `json:"modelContextWindow"`
	} `json:"tokenUsage"`
	Thread struct {
		ID     string `json:"id"`
		Parent string `json:"parentThreadId"`
	} `json:"thread"`
	RequestID json.RawMessage `json:"requestId"`
}

func (c *CodexAppServerClient) handleEvent(msg rpcMessage) {
	if msg.Method == "account/rateLimits/updated" {
		c.mu.Lock()
		f := c.onQuota
		c.mu.Unlock()
		if qs := agent.ParseCodexQuota(msg.Params); f != nil && len(qs) > 0 {
			go f(qs) // it may wait for a caller that waits for this loop
		}
		return
	}
	var ev codexEvent
	if json.Unmarshal(msg.Params, &ev) != nil {
		return
	}
	switch msg.Method {
	case "thread/started":
		if ev.Thread.Parent != "" {
			c.mu.Lock()
			c.parents[ev.Thread.ID] = ev.Thread.Parent
			c.mu.Unlock()
		}
		return
	case "serverRequest/resolved":
		c.dropAsk(canonicalID(ev.RequestID))
		return
	case "thread/tokenUsage/updated":
		c.countTokens(ev)
		return
	}
	if ev.ThreadID == "" {
		return
	}
	c.mu.Lock()
	sink, t := c.sinks[ev.ThreadID], c.threads[ev.ThreadID]
	if t != nil {
		switch msg.Method {
		case "turn/started":
			t.turnID = ev.Turn.ID
		case "turn/completed":
			t.turnID = ""
			clear(t.items)
		case "item/started":
			t.items[ev.Item.ID] = ev.Item
		case "item/completed":
			delete(t.items, ev.Item.ID)
		}
	}
	c.mu.Unlock()
	if msg.Method == "turn/completed" {
		c.endTurn(ev)
		return
	}
	if sink == nil {
		return
	}
	for _, u := range codexUpdates(msg.Method, ev) {
		sink.OnUpdate(u)
	}
}

// endTurn hands the end of a turn to the prompt that waits for it.
func (c *CodexAppServerClient) endTurn(ev codexEvent) {
	c.mu.Lock()
	w := c.turns[ev.ThreadID]
	if w != nil && w.turnID != "" && ev.Turn.ID != "" && w.turnID != ev.Turn.ID {
		w = nil // the end of an earlier one
	}
	c.mu.Unlock()
	if w == nil {
		return
	}
	end := codexTurnEnd{res: SessionPromptResult{StopReason: "end_turn"}}
	switch ev.Turn.Status {
	case "interrupted":
		end.res.StopReason = "cancelled"
	case "failed":
		end.res.StopReason = "error"
		end.err = errors.New("Codex couldn't finish")
		if e := ev.Turn.Error; e != nil && e.Message != "" {
			end.err = errors.New(e.Message)
		}
	}
	select {
	case w.done <- end:
	default:
	}
}

// countTokens passes on what each call to the model used, as it happens, so
// limits also stop a long turn. A subagent's calls count for its agent.
func (c *CodexAppServerClient) countTokens(ev codexEvent) {
	c.mu.Lock()
	id := c.ownerLocked(ev.ThreadID)
	sink, t := c.sinks[id], c.threads[id]
	own := id == ev.ThreadID
	// Resuming a thread repeats its last report: nothing new was used.
	fresh := t != nil && t.turnID != ""
	if t != nil && own {
		fresh = fresh && ev.TurnID == t.turnID && ev.Usage.Total.Total != t.lastTotal
		t.lastTotal = ev.Usage.Total.Total
	}
	c.mu.Unlock()
	if sink == nil {
		return
	}
	u := SessionUpdate{SessionUpdate: "usage_update"}
	if own {
		u.Used, u.Size = ev.Usage.Last.Total, ev.Usage.Window
	}
	if fresh {
		u.Call = ev.Usage.Last.usage()
	}
	sink.OnUpdate(u)
}

// ownerLocked is the thread Tofu opened that a thread, maybe a subagent's,
// belongs to. Called with c.mu held.
func (c *CodexAppServerClient) ownerLocked(id string) string {
	for range 8 {
		if c.sinks[id] != nil || c.parents[id] == "" {
			break
		}
		id = c.parents[id]
	}
	return id
}

// codexUpdates says in ACP's terms what happened in a turn.
func codexUpdates(method string, ev codexEvent) []SessionUpdate {
	switch method {
	case "item/agentMessage/delta", "item/plan/delta":
		return codexText("agent_message_chunk", ev.ItemID, ev.Delta)
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		return codexText("agent_thought_chunk", ev.ItemID, ev.Delta)
	case "turn/plan/updated":
		u := SessionUpdate{SessionUpdate: "plan"}
		for _, s := range ev.Plan {
			st := s.Status
			if st == "inProgress" {
				st = "in_progress"
			}
			u.Entries = append(u.Entries, PlanEntry{Content: s.Step, Status: st})
		}
		return []SessionUpdate{u}
	case "item/started":
		return codexCalls(ev.Item)
	case "item/completed":
		return codexResults(ev.Item)
	}
	return nil
}

func codexText(kind, id, text string) []SessionUpdate {
	if text == "" {
		return nil
	}
	raw, _ := json.Marshal(map[string]string{"type": "text", "text": text})
	return []SessionUpdate{{SessionUpdate: kind, MessageID: id, Content: raw}}
}

// codexCalls describes a tool call, one for each file when it changes several.
func codexCalls(it codexItem) []SessionUpdate {
	u := SessionUpdate{SessionUpdate: "tool_call", ToolCallID: it.ID, Status: "in_progress"}
	switch it.Type {
	case "commandExecution":
		cmd := codexCommand(it.Command)
		u.Name, u.Kind, u.Title, u.RawInput = "shell", "execute", cmd, map[string]any{"command": cmd}
	case "fileChange":
		var out []SessionUpdate
		for i, ch := range it.Changes {
			f := u
			f.ToolCallID = changeID(it.ID, i)
			f.Name, f.Kind, f.Title = "edit", "edit", ch.Path
			before, after := splitDiff(ch.Diff)
			switch ch.Kind.Type {
			case "add":
				f.Name, f.RawInput = "write", map[string]any{"path": ch.Path, "content": ch.Diff}
			case "delete":
				f.RawInput = map[string]any{"path": ch.Path, "oldString": ch.Diff, "newString": ""}
			default:
				f.RawInput = map[string]any{"path": ch.Path, "oldString": before, "newString": after}
			}
			out = append(out, f)
		}
		return out
	case "mcpToolCall":
		u.Name, u.Kind, u.Title = "call_mcp_tool", "other", it.Server+": "+it.Tool
		u.RawInput = mcpInput(it.Server, it.Tool, it.Arguments)
	case "collabAgentToolCall":
		if it.Prompt == "" {
			return nil
		}
		u.Name, u.Kind, u.Title = "subagent", "other", "Subagent: "+it.Prompt
	default:
		return nil // the rest is known when it ends, or not worth showing
	}
	return []SessionUpdate{u}
}

func changeID(item string, i int) string {
	if i == 0 {
		return item
	}
	return fmt.Sprintf("%s/%d", item, i)
}

func mcpInput(server, tool string, args json.RawMessage) map[string]any {
	in := map[string]any{"ServerName": server, "ToolName": tool}
	if len(args) > 0 && string(args) != "null" {
		in["Arguments"] = args
	}
	return in
}

func codexResults(it codexItem) []SessionUpdate {
	u := SessionUpdate{SessionUpdate: "tool_call_update", ToolCallID: it.ID, Status: "completed"}
	if it.Status == "failed" || it.Status == "declined" {
		u.Status = "failed"
	}
	text, n := it.Output, 1
	switch it.Type {
	case "commandExecution":
	case "fileChange":
		n = len(it.Changes)
	case "mcpToolCall":
		if it.Result != nil {
			var parts []string
			for _, p := range it.Result.Content {
				if p.Text != "" {
					parts = append(parts, p.Text)
				}
			}
			text = strings.Join(parts, "\n")
		}
		if it.Error != nil {
			text = it.Error.Message
		}
	case "collabAgentToolCall":
		if it.Prompt == "" {
			return nil
		}
	case "webSearch": // what it looked for is only known now
		call := SessionUpdate{SessionUpdate: "tool_call", ToolCallID: it.ID, Name: "web_search", Kind: "fetch", Title: it.Query}
		return []SessionUpdate{call, u}
	default:
		return nil
	}
	if text == "" && it.Status == "declined" {
		text = "Not allowed"
	}
	u.Content, _ = json.Marshal([]ToolContentItem{{Type: "text", Text: text}})
	var out []SessionUpdate
	for i := range n {
		u.ToolCallID = changeID(it.ID, i)
		out = append(out, u)
	}
	return out
}

// splitDiff takes the text before and after out of a unified diff.
func splitDiff(diff string) (before, after string) {
	var a, b strings.Builder
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "@@"), strings.HasPrefix(line, `\`):
		case strings.HasPrefix(line, "-"):
			a.WriteString(line[1:])
		case strings.HasPrefix(line, "+"):
			b.WriteString(line[1:])
		case strings.HasPrefix(line, " "):
			a.WriteString(line[1:])
			b.WriteString(line[1:])
		}
	}
	return a.String(), b.String()
}

// Codex runs every command through a shell and says so: `"C:\\…\\powershell.exe"
// -Command "Get-Content a.txt"`, `/bin/zsh -lc 'ls'`.
var codexShell = regexp.MustCompile(`(?is)^("[^"]*(?:powershell|pwsh|bash|zsh|sh)(?:\.exe)?"|(?:\S*[/\\])?(?:powershell|pwsh|bash|zsh|sh)(?:\.exe)?)(?: -NoProfile| -NoLogo)* -(?:Command|lc|c) (.+)$`)

// codexCommand is the command itself, without that shell. One that isn't a
// single quoted argument is shown whole.
func codexCommand(s string) string {
	m := codexShell.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	in := m[2]
	switch {
	case len(in) > 1 && in[0] == '"' && in[len(in)-1] == '"':
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`").Replace(in[1 : len(in)-1])
	case len(in) > 1 && in[0] == '\'' && in[len(in)-1] == '\'':
		return strings.ReplaceAll(in[1:len(in)-1], `'\''`, `'`)
	case !strings.ContainsAny(in, " \t"):
		return in
	}
	return s
}

// --- what Codex asks ---

type codexRequest struct {
	ThreadID    string         `json:"threadId"`
	ItemID      string         `json:"itemId"`
	Command     string         `json:"command"`
	Reason      string         `json:"reason"`
	GrantRoot   string         `json:"grantRoot"`
	Permissions map[string]any `json:"permissions"`
	// An MCP server's question, or Codex's own about calling one of its tools.
	ServerName string `json:"serverName"`
	Message    string `json:"message"`
	Meta       struct {
		Kind    string          `json:"codex_approval_kind"`
		Tool    string          `json:"tool_name"`
		Params  json.RawMessage `json:"tool_params"`
		Persist []string        `json:"persist"`
	} `json:"_meta"`
	Questions []codexQuestion `json:"questions"`
}

type codexQuestion struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	Options  []struct {
		Label string `json:"label"`
	} `json:"options"`
}

const (
	codexAllow        = "accept"
	codexAllowSession = "acceptForSession"
	codexDeny         = "decline"
	codexCancel       = "cancel"
)

func codexOptions(session bool) []PermissionOption {
	out := []PermissionOption{{OptionID: codexAllow, Name: "Allow", Kind: "allow_once"}}
	if session {
		out = append(out, PermissionOption{OptionID: codexAllowSession, Name: "Allow for this session", Kind: "allow_always"})
	}
	return append(out, PermissionOption{OptionID: codexDeny, Name: "Deny", Kind: "reject_once"})
}

// handleRequest answers a request of Codex with what the user, or their
// chosen mode, decides. Requests Tofu doesn't know are refused: among them
// the ones for sign-in tokens, which Tofu never touches.
func (c *CodexAppServerClient) handleRequest(msg rpcMessage) {
	var p codexRequest
	_ = json.Unmarshal(msg.Params, &p)
	key := canonicalID(msg.ID)
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.asks[key] = cancel
	c.mu.Unlock()
	defer c.dropAsk(key)
	go func() {
		select {
		case <-c.done:
			cancel()
		case <-ctx.Done():
		}
	}()

	reply := rpcMessage{JSONRPC: "2.0", ID: msg.ID}
	if res := c.answer(ctx, msg.Method, p); res != nil {
		reply.Result, _ = json.Marshal(res)
	} else {
		reply.Error = &RPCError{Code: -32601, Message: "method not supported by tofu client: " + msg.Method}
	}
	_ = c.writeMessage(reply)
}

func (c *CodexAppServerClient) dropAsk(key string) {
	c.mu.Lock()
	cancel := c.asks[key]
	delete(c.asks, key)
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *CodexAppServerClient) answer(ctx context.Context, method string, p codexRequest) any {
	call := SessionUpdate{ToolCallID: p.ItemID, Name: method, Kind: "execute", Title: p.Reason}
	switch method {
	case "item/commandExecution/requestApproval":
		call.Title = "Run a command"
		if p.Reason != "" {
			call.Title = p.Reason
		}
		call.RawInput = map[string]any{"CommandLine": codexCommand(p.Command)}
		return map[string]any{"decision": c.ask(ctx, p.ThreadID, call, codexOptions(true))}

	case "item/fileChange/requestApproval":
		call.Kind = "edit"
		call.Title, call.RawInput = c.changeAsked(p)
		return map[string]any{"decision": c.ask(ctx, p.ThreadID, call, codexOptions(true))}

	case "item/permissions/requestApproval":
		if call.Title == "" {
			call.Title = "Allow more access"
		}
		call.RawInput = p.Permissions
		granted, scope := map[string]any{}, "turn"
		switch c.ask(ctx, p.ThreadID, call, codexOptions(true)) {
		case codexAllowSession:
			scope = "session"
			fallthrough
		case codexAllow:
			for k, v := range p.Permissions {
				if v != nil {
					granted[k] = v
				}
			}
		}
		return map[string]any{"permissions": granted, "scope": scope}

	case "mcpServer/elicitation/request":
		return c.answerMCP(ctx, p)

	case "item/tool/requestUserInput":
		answers := map[string]any{}
		for _, q := range p.Questions {
			if a := c.askQuestion(ctx, p, q); a != "" {
				answers[q.ID] = map[string]any{"answers": []string{a}}
			}
		}
		return map[string]any{"answers": answers}
	}
	return nil
}

// answerMCP answers Codex's question about calling an MCP tool. A form of the
// server itself is declined: Tofu has nowhere to fill it in.
func (c *CodexAppServerClient) answerMCP(ctx context.Context, p codexRequest) any {
	if p.Meta.Kind != "mcp_tool_call" {
		return map[string]any{"action": "decline", "content": nil, "_meta": nil}
	}
	call := SessionUpdate{
		ToolCallID: p.ServerName + "/" + p.Meta.Tool, Name: "call_mcp_tool", Kind: "other",
		Title: p.ServerName + ": " + p.Meta.Tool, RawInput: mcpInput(p.ServerName, p.Meta.Tool, p.Meta.Params),
	}
	session := false
	for _, s := range p.Meta.Persist {
		session = session || s == "session"
	}
	out := map[string]any{"action": "decline", "content": nil, "_meta": nil}
	switch c.ask(ctx, p.ThreadID, call, codexOptions(session)) {
	case codexAllow:
		out["action"], out["content"] = "accept", map[string]any{}
	case codexAllowSession:
		out["action"], out["content"], out["_meta"] = "accept", map[string]any{}, map[string]any{"persist": "session"}
	case codexCancel:
		out["action"] = "cancel"
	}
	return out
}

func (c *CodexAppServerClient) askQuestion(ctx context.Context, p codexRequest, q codexQuestion) string {
	if len(q.Options) == 0 {
		return ""
	}
	var opts []PermissionOption
	for _, o := range q.Options {
		opts = append(opts, PermissionOption{OptionID: o.Label, Name: o.Label, Kind: "allow_once"})
	}
	call := SessionUpdate{ToolCallID: p.ItemID + "/" + q.ID, Name: "ask_question", Kind: "other", Title: q.Question}
	if a := c.ask(ctx, p.ThreadID, call, opts); a != codexCancel {
		return a
	}
	return ""
}

// changeAsked names the files of a change and shows it.
func (c *CodexAppServerClient) changeAsked(p codexRequest) (string, map[string]any) {
	c.mu.Lock()
	var it codexItem
	if t := c.threads[p.ThreadID]; t != nil {
		it = t.items[p.ItemID]
	}
	c.mu.Unlock()
	var names, diffs []string
	for _, ch := range it.Changes {
		names = append(names, filepath.Base(ch.Path))
		diffs = append(diffs, ch.Path+"\n"+strings.TrimRight(ch.Diff, "\n"))
	}
	title := "Change files"
	if len(names) > 0 {
		title = "Change " + strings.Join(names, ", ")
	}
	if p.GrantRoot != "" { // a yes opens the whole folder, so say it
		title += " and let it write in " + p.GrantRoot
	}
	if p.Reason != "" {
		title += ": " + p.Reason
	}
	if len(diffs) == 0 {
		return title, nil
	}
	return title, map[string]any{"diff": strings.Join(diffs, "\n\n")}
}

// ask shows a request to the user of the thread, or of the agent whose
// subagent it is, and returns the id of the chosen option.
func (c *CodexAppServerClient) ask(ctx context.Context, thread string, call SessionUpdate, opts []PermissionOption) string {
	c.mu.Lock()
	id := c.ownerLocked(thread)
	sink := c.sinks[id]
	c.mu.Unlock()
	if sink == nil {
		return codexDeny
	}
	out := sink.OnPermission(ctx, RequestPermissionParams{SessionID: id, ToolCall: call, Options: opts})
	if out.Outcome == "selected" && out.OptionID != "" {
		return out.OptionID
	}
	return codexCancel
}
