package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// codexServer stands in for `codex app-server`: it answers calls with reply
// and keeps what it was sent.
type codexServer struct {
	mu    sync.Mutex
	w     io.Writer
	calls []rpcMessage
	reply map[string]string
}

func startCodex(t *testing.T, reply map[string]string) (*CodexAppServerClient, *codexServer) {
	t.Helper()
	cr, cw := io.Pipe()
	sr, sw := io.Pipe()
	s := &codexServer{w: sw, reply: map[string]string{
		"model/list": `{"data":[
			{"id":"luna","displayName":"Luna","defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"}]},
			{"id":"sol","displayName":"Sol","defaultReasoningEffort":"high","supportedReasoningEfforts":[{"reasoningEffort":"high"}]},
			{"id":"secret","hidden":true}]}`,
		"thread/start": `{"thread":{"id":"thr-1"},"model":"luna","reasoningEffort":null,"sandbox":{"type":"readOnly","networkAccess":false}}`,
		"turn/start":   `{"turn":{"id":"turn-1"}}`,
	}}
	for k, v := range reply {
		s.reply[k] = v
	}
	go func() {
		sc := bufio.NewScanner(cr)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var m rpcMessage
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			s.mu.Lock()
			s.calls = append(s.calls, m)
			res := s.reply[m.Method]
			s.mu.Unlock()
			if m.Method != "" && len(m.ID) > 0 {
				if res == "" {
					res = "{}"
				}
				s.send(`{"id":` + string(m.ID) + `,"result":` + strings.ReplaceAll(res, "\n", "") + `}`)
			}
		}
	}()
	c := NewCodexPipeClient(cw, sr, nil)
	t.Cleanup(func() { c.Close(); cr.Close(); sw.Close() })
	return c, s
}

func (s *codexServer) send(line string) { _, _ = io.WriteString(s.w, line+"\n") }

// last is what the newest call of a method was sent, or answered with "".
func (s *codexServer) last(method string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range slices.Backward(s.calls) {
		if m.Method == method {
			if method == "" {
				return string(m.Result)
			}
			return string(m.Params)
		}
	}
	return ""
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out waiting for " + what)
}

// A real turn, scrubbed: what the chat shows, what it asks and what it used
// (ADR 0052).
func TestCodexSample(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/samples/acp/codex_turn.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	c, s := startCodex(t, nil)
	quota := make(chan []agent.Quota, 64)
	c.OnQuota(func(qs []agent.Quota) { quota <- qs })
	ctx := t.Context()
	if _, err := c.SessionNew(ctx, SessionNewParams{Cwd: `C:\code\proj`}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "t.jsonl")
	tw, err := NewTranscriptWriter(path, `C:\code\proj`, "codex")
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close()
	var asked []string
	var ctxUsed, ctxSize int64
	c.BindSession("thr-1", &testSink{tw: tw, permFn: func(r RequestPermissionParams) PermissionOutcome {
		body := r.ToolCall.RawInput["CommandLine"]
		if body == nil {
			body = r.ToolCall.RawInput["ToolName"]
		}
		if body == nil {
			body = r.ToolCall.RawInput["diff"]
		}
		asked = append(asked, r.ToolCall.Title+" | "+body.(string))
		return PermissionOutcome{Outcome: "selected", OptionID: "accept"}
	}, onUpdate: func(u SessionUpdate) {
		if u.Size > 0 {
			ctxUsed, ctxSize = u.Used, u.Size
		}
	}})
	done := make(chan SessionPromptResult, 1)
	go func() {
		res, err := c.SessionPrompt(ctx, SessionPromptParams{SessionID: "thr-1", Prompt: []ContentBlock{{Type: "text", Text: "go"}}})
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	waitFor(t, "the turn to start", func() bool { return s.last("turn/start") != "" })
	s.send(`{"method":"turn/plan/updated","params":{"threadId":"thr-1","plan":[{"step":"Look","status":"completed"},{"step":"Change","status":"inProgress"}]}}`)
	answers := 0
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		s.send(line)
		var m rpcMessage
		if json.Unmarshal([]byte(line), &m) == nil && len(m.ID) > 0 {
			answers++
			waitFor(t, "an answer", func() bool { return s.count("") >= answers })
		}
	}
	if res := <-done; res.StopReason != "end_turn" {
		t.Fatalf("%+v", res)
	}
	tw.EndTurn(nil, "end_turn")

	want := []string{
		"who: whoami | whoami",
		"Run a command | Get-Content -Raw .\\hello.txt",
		"Change hello.txt | C:\\code\\proj\\hello.txt\n@@ -1 +1 @@\n-hi\n+hello",
	}
	if !slices.Equal(asked, want) {
		t.Fatalf("asked %q", asked)
	}
	if ctxUsed < 16000 || ctxSize < 100_000 {
		t.Fatalf("context %d of %d", ctxUsed, ctxSize)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var tools []string
	var total agent.Tokens
	steps, text := 0, ""
	for line := range strings.Lines(string(out)) {
		var rec agent.ACPRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if u, ok := agent.UsageOf("codex", []byte(line)); ok {
			total = total.Add(u.Tokens)
		}
		steps = max(steps, len(rec.Plan))
		if rec.Item != nil && rec.Item.Kind == agent.ItemText {
			text = rec.Item.Text
		}
		if rec.Item != nil && rec.Item.Tool != nil {
			tools = append(tools, rec.Item.Tool.Kind+" "+rec.Item.Tool.Title)
		}
	}
	if !slices.Equal(tools, []string{"other who: whoami", "run Get-Content -Raw .\\hello.txt", "edit hello.txt"}) {
		t.Fatalf("tools %q", tools)
	}
	if steps != 2 || !strings.HasPrefix(text, "Done:") {
		t.Fatalf("%d steps, text %q", steps, text)
	}
	// The sum of its calls is what Codex says for the whole conversation.
	var last struct {
		Usage struct{ Total codexTokens } `json:"tokenUsage"`
	}
	for line := range strings.Lines(string(raw)) {
		var m rpcMessage
		if json.Unmarshal([]byte(line), &m) == nil && m.Method == "thread/tokenUsage/updated" {
			_ = json.Unmarshal(m.Params, &last)
		}
	}
	if total.Total() != last.Usage.Total.Total {
		t.Fatalf("counted %d tokens of %d", total.Total(), last.Usage.Total.Total)
	}
	if q := (<-quota)[0]; q.Pool != "codex" || q.Window != agent.Window5h || q.Minutes != 1440 || q.Resets == 0 {
		t.Fatalf("quota %+v", q)
	}
}

func TestCodexSettings(t *testing.T) {
	c, s := startCodex(t, nil)
	ctx := t.Context()
	res, err := c.SessionNew(ctx, SessionNewParams{Cwd: "/p", MCPServers: []MCPServer{{
		Name: "tofu", Command: "tofu", Args: []string{"mcp"}, Env: []EnvVar{{"TOFU_AGENT_ID", "A1"}}, Allowed: []string{"mem_get"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if p := s.last("thread/start"); !strings.Contains(p, `"env":{"TOFU_AGENT_ID":"A1"}`) || !strings.Contains(p, `"mem_get":{"approval_mode":"approve"}`) {
		t.Fatalf("start %s", p)
	}
	if o := res.ConfigOptions; o[0].CurrentValue != "luna" || len(o[0].Options) != 2 || o[1].CurrentValue != "medium" || o[2].CurrentValue != "" {
		t.Fatalf("options %+v", o)
	}

	// turn sends a prompt and returns the settings it went with.
	turn := func() map[string]any {
		t.Helper()
		done := make(chan error, 1)
		before := s.count("turn/start")
		go func() {
			_, err := c.SessionPrompt(ctx, SessionPromptParams{SessionID: "thr-1", Prompt: []ContentBlock{{Type: "image", MimeType: "image/png", Data: "AA=="}}})
			done <- err
		}()
		waitFor(t, "the turn", func() bool { return s.count("turn/start") > before })
		s.send(`{"method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"turn-1","status":"completed"}}}`)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		var p map[string]any
		if err := json.Unmarshal([]byte(s.last("turn/start")), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	set := func(id, v string) {
		t.Helper()
		if _, err := c.SetConfigOption(ctx, "thr-1", id, v); err != nil {
			t.Fatal(err)
		}
	}
	p := turn()
	if p["approvalPolicy"] != nil || p["model"] != "luna" {
		t.Fatalf("as configured: %v", p)
	}
	if in := p["input"].([]any)[0].(map[string]any); in["url"] != "data:image/png;base64,AA==" {
		t.Fatalf("image %v", in)
	}
	for _, m := range []struct{ mode, policy, reviewer, sandbox string }{
		{"default", "on-request", "user", "workspaceWrite"},
		{"auto", "on-request", "auto_review", "workspaceWrite"},
		{"plan", "on-request", "user", "readOnly"},
		{"bypass", "never", "user", "dangerFullAccess"},
	} {
		set("mode", m.mode)
		p := turn()
		if p["approvalPolicy"] != m.policy || p["approvalsReviewer"] != m.reviewer || p["sandboxPolicy"].(map[string]any)["type"] != m.sandbox {
			t.Fatalf("%s: %v", m.mode, p)
		}
	}
	set("effort", "low")
	if p := turn(); p["effort"] != "low" {
		t.Fatalf("effort %v", p)
	}
	set("model", "sol") // it doesn't take "low"
	if p := turn(); p["model"] != "sol" || p["effort"] != "high" {
		t.Fatalf("model %v", p)
	}
	if _, err := c.SetConfigOption(ctx, "thr-2", "model", "sol"); err == nil {
		t.Fatal("set an option of a thread that isn't open")
	}

	if err := c.SessionClose(ctx, "thr-1"); err != nil || s.last("thread/unsubscribe") == "" || s.last("thread/archive") != "" {
		t.Fatalf("close: %v", err)
	}
}

func (s *codexServer) count(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.calls {
		if m.Method == method {
			n++
		}
	}
	return n
}

func TestCodexTurnFails(t *testing.T) {
	c, s := startCodex(t, nil)
	if _, err := c.SessionNew(t.Context(), SessionNewParams{Cwd: "/p"}); err != nil {
		t.Fatal(err)
	}
	for status, want := range map[string]string{"failed": "You've hit your usage limit", "interrupted": ""} {
		before := s.count("turn/start")
		type end struct {
			res SessionPromptResult
			err error
		}
		done := make(chan end, 1)
		go func() {
			res, err := c.SessionPrompt(t.Context(), SessionPromptParams{SessionID: "thr-1"})
			done <- end{res, err}
		}()
		waitFor(t, "the turn", func() bool { return s.count("turn/start") > before })
		s.send(`{"method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"turn-1","status":"` + status + `","error":{"message":"You've hit your usage limit"}}}}`)
		e := <-done
		if want == "" && (e.err != nil || e.res.StopReason != "cancelled") || want != "" && (e.err == nil || e.err.Error() != want) {
			t.Fatalf("%s: %+v", status, e)
		}
	}
}

// What Codex asks gets an answer in the form each question takes.
func TestCodexAnswers(t *testing.T) {
	c, s := startCodex(t, nil)
	if _, err := c.SessionNew(t.Context(), SessionNewParams{Cwd: "/p"}); err != nil {
		t.Fatal(err)
	}
	pick := ""
	c.BindSession("thr-1", &testSink{permFn: func(r RequestPermissionParams) PermissionOutcome {
		if pick == "" {
			return PermissionOutcome{Outcome: "cancelled"}
		}
		return PermissionOutcome{Outcome: "selected", OptionID: pick}
	}})
	s.send(`{"method":"thread/started","params":{"thread":{"id":"sub-1","parentThreadId":"thr-1"}}}`)
	mcp := `"serverName":"tofu","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"task_done","persist":["session"]}`
	for _, x := range []struct{ method, params, pick, want string }{
		{"item/commandExecution/requestApproval", `"threadId":"thr-1","command":"ls"`, "acceptForSession", `{"decision":"acceptForSession"}`},
		{"item/commandExecution/requestApproval", `"threadId":"sub-1","command":"ls"`, "accept", `{"decision":"accept"}`},
		{"item/commandExecution/requestApproval", `"threadId":"unknown","command":"ls"`, "accept", `{"decision":"decline"}`},
		{"item/fileChange/requestApproval", `"threadId":"thr-1"`, "", `{"decision":"cancel"}`},
		{"mcpServer/elicitation/request", `"threadId":"thr-1",` + mcp, "accept", `{"_meta":null,"action":"accept","content":{}}`},
		{"mcpServer/elicitation/request", `"threadId":"thr-1",` + mcp, "acceptForSession", `{"_meta":{"persist":"session"},"action":"accept","content":{}}`},
		{"mcpServer/elicitation/request", `"threadId":"thr-1","serverName":"x","message":"Your card?"`, "accept", `{"_meta":null,"action":"decline","content":null}`},
		{"item/permissions/requestApproval", `"threadId":"thr-1","permissions":{"network":{"enabled":true},"fileSystem":null}`, "accept", `{"permissions":{"network":{"enabled":true}},"scope":"turn"}`},
		{"item/permissions/requestApproval", `"threadId":"thr-1","permissions":{"network":{"enabled":true}}`, "decline", `{"permissions":{},"scope":"turn"}`},
		{"item/tool/requestUserInput", `"threadId":"thr-1","questions":[{"id":"q","question":"Which?","options":[{"label":"Red"}]}]`, "Red", `{"answers":{"q":{"answers":["Red"]}}}`},
		{"account/chatgptAuthTokens/refresh", `"reason":"expired"`, "accept", ``},
	} {
		pick = x.pick
		n := s.count("")
		s.send(`{"id":"r1","method":"` + x.method + `","params":{` + x.params + `}}`)
		waitFor(t, x.method, func() bool { return s.count("") > n })
		if got := s.last(""); got != x.want {
			t.Fatalf("%s %s: %s", x.method, x.params, got)
		}
	}
}

func TestCodexResumesArchived(t *testing.T) {
	c, s := startCodex(t, map[string]string{"thread/resume": `{"thread":{"id":"thr-9"},"model":"luna"}`})
	if res, err := c.SessionResume(context.Background(), SessionResumeParams{SessionID: "thr-9"}); err != nil || res.SessionID != "thr-9" {
		t.Fatalf("%+v %v", res, err)
	}
	if !strings.Contains(s.last("thread/resume"), `"excludeTurns":true`) {
		t.Fatal("asked for the whole history")
	}
}

func TestCodexCommand(t *testing.T) {
	for in, want := range map[string]string{
		`"C:\\WINDOWS\\powershell.exe" -Command "Set-Content a.txt \"x\""`: `Set-Content a.txt "x"`,
		`/bin/zsh -lc 'echo '\''hi'\'''`:                                   `echo 'hi'`,
		`bash -lc ls`:                                                      `ls`,
		`git push -c "x"`:                                                  `git push -c "x"`,
		`bash -c 'a' && rm b`:                                              `bash -c 'a' && rm b`,
	} {
		if got := codexCommand(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
