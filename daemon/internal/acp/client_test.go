package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// fakeACPServer simulates a multiplexed ACP v1 server over io.Pipe, matching
// the verified wire format in docs/samples/acp/.
type fakeACPServer struct {
	r   io.Reader
	w   io.Writer
	wmu sync.Mutex

	mu       sync.Mutex
	nextSess int
	sessions map[string]map[string]string // sessionID -> configId -> value
	cancels  map[string]int
	perms    []PermissionOutcome
}

func startFakeACPServer(t *testing.T) (*Client, *fakeACPServer, func()) {
	t.Helper()
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	srv := &fakeACPServer{
		r:        c2sR,
		w:        s2cW,
		sessions: map[string]map[string]string{},
		cancels:  map[string]int{},
	}
	go srv.serve()
	cli := NewPipeClient(c2sW, s2cR, nil)
	cleanup := func() {
		_ = cli.Close()
		_ = c2sR.Close()
		_ = s2cW.Close()
	}
	return cli, srv, cleanup
}

func (s *fakeACPServer) send(msg any) {
	b, _ := json.Marshal(msg)
	b = append(b, '\n')
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, _ = s.w.Write(b)
}

func (s *fakeACPServer) serve() {
	sc := bufio.NewScanner(s.r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	permChs := map[string]chan PermissionResponse{}
	var pmu sync.Mutex

	for sc.Scan() {
		var msg rpcMessage
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		if msg.Method == "" && len(msg.ID) > 0 {
			// Response to our server->client permission request.
			key := canonicalID(msg.ID)
			pmu.Lock()
			ch := permChs[key]
			delete(permChs, key)
			pmu.Unlock()
			if ch != nil {
				var pr PermissionResponse
				_ = json.Unmarshal(msg.Result, &pr)
				ch <- pr
			}
			continue
		}
		go func(m rpcMessage) {
			switch m.Method {
			case "initialize":
				s.send(map[string]any{
					"jsonrpc": "2.0",
					"id":      m.ID,
					"result": map[string]any{
						"protocolVersion": 1,
						"agentInfo":       map[string]any{"name": "Fake ACP", "version": "1.0.0"},
						"agentCapabilities": map[string]any{
							"loadSession": true,
							"_meta": map[string]any{
								"antigravity": map[string]any{
									"systemPrompt": map[string]any{"append": true},
									"turnUsage":    true,
								},
							},
						},
					},
				})
			case "session/new":
				s.mu.Lock()
				s.nextSess++
				sid := fmt.Sprintf("sess-%d", s.nextSess)
				s.sessions[sid] = map[string]string{"model": "gemini-4-neon", "thought_level": "high", "mode": "default"}
				s.mu.Unlock()
				s.send(map[string]any{
					"jsonrpc": "2.0",
					"id":      m.ID,
					"result": map[string]any{
						"sessionId": sid,
						"configOptions": []map[string]any{
							{"id": "model", "name": "Model", "currentValue": "gemini-4-neon"},
							{"id": "thought_level", "name": "Thinking Level", "currentValue": "high"},
							{"id": "mode", "name": "Mode", "currentValue": "default"},
						},
					},
				})
			case "session/resume":
				var p SessionResumeParams
				_ = json.Unmarshal(m.Params, &p)
				s.send(map[string]any{
					"jsonrpc": "2.0",
					"id":      m.ID,
					"result":  map[string]any{"sessionId": p.SessionID},
				})
			case "session/close":
				s.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
			case "session/cancel":
				var p SessionCancelParams
				_ = json.Unmarshal(m.Params, &p)
				s.mu.Lock()
				s.cancels[p.SessionID]++
				s.mu.Unlock()
			case "session/set_config_option":
				var p SessionSetConfigOptionParams
				_ = json.Unmarshal(m.Params, &p)
				s.mu.Lock()
				if cfg := s.sessions[p.SessionID]; cfg != nil {
					cfg[p.ConfigID] = p.Value
				}
				s.mu.Unlock()
				s.send(map[string]any{
					"jsonrpc": "2.0",
					"id":      m.ID,
					"result": map[string]any{
						"configOptions": []map[string]any{
							{"id": p.ConfigID, "currentValue": p.Value},
						},
					},
				})
			case "session/prompt":
				var p SessionPromptParams
				_ = json.Unmarshal(m.Params, &p)
				txt := ""
				if len(p.Prompt) > 0 {
					txt = p.Prompt[0].Text
				}
				// Emit thought + tool_call + request_permission (with string id!) + tool result + message + usage.
				s.send(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "agent_thought_chunk",
							"content":       map[string]any{"type": "text", "text": "Thinking about " + txt},
						},
					},
				})
				s.send(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "plan",
							"entries": []map[string]any{
								{"content": "Run command", "status": "in_progress"},
								{"content": "Report output", "status": "pending"},
							},
						},
					},
				})
				if strings.Contains(txt, "NEED_PERM") {
					s.send(map[string]any{
						"jsonrpc": "2.0", "method": "session/update",
						"params": map[string]any{
							"sessionId": p.SessionID,
							"update": map[string]any{
								"sessionUpdate": "tool_call",
								"toolCallId":    "tc-1",
								"name":          "run_command",
								"kind":          "execute",
								"title":         "echo hi",
								"status":        "pending",
								"rawInput":      map[string]any{"CommandLine": "echo hi"},
							},
						},
					})
					permID := "perm-" + p.SessionID
					ch := make(chan PermissionResponse, 1)
					pmu.Lock()
					permChs[permID] = ch
					pmu.Unlock()
					s.send(map[string]any{
						"jsonrpc": "2.0",
						"id":      permID, // string id, matching real agy acp!
						"method":  "session/request_permission",
						"params": map[string]any{
							"sessionId": p.SessionID,
							"toolCall":  map[string]any{"toolCallId": "tc-1", "name": "run_command", "title": "echo hi"},
							"options": []map[string]any{
								{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
								{"optionId": "deny", "name": "Deny", "kind": "reject_once"},
							},
						},
					})
					pr := <-ch
					s.mu.Lock()
					s.perms = append(s.perms, pr.Outcome)
					s.mu.Unlock()
					st := "completed"
					outText := "hi"
					if pr.Outcome.Outcome != "selected" || pr.Outcome.OptionID != "allow" {
						st = "failed"
						outText = "user denied permission"
					}
					s.send(map[string]any{
						"jsonrpc": "2.0", "method": "session/update",
						"params": map[string]any{
							"sessionId": p.SessionID,
							"update": map[string]any{
								"sessionUpdate": "tool_call_update",
								"toolCallId":    "tc-1",
								"name":          "run_command",
								"status":        st,
								"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": outText}}},
							},
						},
					})
				}
				s.send(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"messageId":     "m1",
							"content":       map[string]any{"type": "text", "text": "Reply to " + txt},
						},
					},
				})
				s.send(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "usage_update",
							"used":          1200,
							"size":          1048576,
						},
					},
				})
				s.send(map[string]any{
					"jsonrpc": "2.0",
					"id":      m.ID,
					"result": map[string]any{
						"stopReason": "end_turn",
						"usage": map[string]any{
							"inputTokens":      1000,
							"outputTokens":     200,
							"cachedReadTokens": 500,
						},
					},
				})
			}
		}(msg)
	}
}

type testSink struct {
	mu      sync.Mutex
	updates []SessionUpdate
	permFn  func(RequestPermissionParams) PermissionOutcome
	exited  chan error
	tw      *TranscriptWriter

	onUpdate func(SessionUpdate)
}

func (s *testSink) OnUpdate(u SessionUpdate) {
	s.mu.Lock()
	s.updates = append(s.updates, u)
	s.mu.Unlock()
	if s.tw != nil {
		s.tw.HandleUpdate(u)
	}
	if s.onUpdate != nil {
		s.onUpdate(u)
	}
}

func (s *testSink) OnPermission(ctx context.Context, req RequestPermissionParams) PermissionOutcome {
	if s.permFn != nil {
		return s.permFn(req)
	}
	return PermissionOutcome{Outcome: "selected", OptionID: "allow"}
}

func (s *testSink) OnExit(err error) {
	if s.exited != nil {
		select {
		case s.exited <- err:
		default:
		}
	}
}

func TestClientMultiplexFiveSessionsAndPermissions(t *testing.T) {
	cli, srv, cleanup := startFakeACPServer(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	initRes, err := cli.Initialize(ctx)
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	if !initRes.AgentCapabilities.SupportsSystemPromptAppend() {
		t.Fatalf("expected systemPrompt.append capability")
	}

	// Launch 5 parallel sessions in one multiplexed client.
	const n = 5
	var wg sync.WaitGroup
	errs := make(chan error, n)
	dir := t.TempDir()

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p := SessionNewParams{Cwd: dir}
			p.WithAntigravitySystemPromptAppend(fmt.Sprintf("Role: worker-%d", idx))
			sr, err := cli.SessionNew(ctx, p)
			if err != nil {
				errs <- fmt.Errorf("new %d: %w", idx, err)
				return
			}
			tw, err := NewTranscriptWriter(filepath.Join(dir, fmt.Sprintf("ag-%d.jsonl", idx)), dir, "agy-gemini")
			if err != nil {
				errs <- err
				return
			}
			defer tw.Close()

			allow := idx%2 == 0
			sink := &testSink{
				tw: tw,
				permFn: func(req RequestPermissionParams) PermissionOutcome {
					if allow {
						return PermissionOutcome{Outcome: "selected", OptionID: "allow"}
					}
					return PermissionOutcome{Outcome: "selected", OptionID: "deny"}
				},
			}
			cli.BindSession(sr.SessionID, sink)
			defer cli.UnbindSession(sr.SessionID)

			if _, err := cli.SetConfigOption(ctx, sr.SessionID, "model", "gemini-helium"); err != nil {
				errs <- fmt.Errorf("set_config %d: %w", idx, err)
				return
			}
			promptText := fmt.Sprintf("NEED_PERM task-%d", idx)
			_ = tw.WriteUser(promptText, nil, 0)
			res, err := cli.SessionPrompt(ctx, SessionPromptParams{
				SessionID: sr.SessionID,
				Prompt:    []ContentBlock{{Type: "text", Text: promptText}},
			})
			if err != nil {
				errs <- fmt.Errorf("prompt %d: %w", idx, err)
				return
			}
			tw.EndTurn(res.Usage, res.StopReason)
			if res.StopReason != "end_turn" {
				errs <- fmt.Errorf("unexpected stopReason: %s", res.StopReason)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// Verify transcript round-trip through transcript.Before and agent.UsageOf!
	src := transcript.Source{Path: filepath.Join(dir, "ag-0.jsonl"), Kind: "agy", Opts: agent.LineOpts{Cwd: dir}}
	page, err := transcript.Before(src, -1, 50)
	if err != nil {
		t.Fatalf("transcript.Before: %v", err)
	}
	var kinds []string
	for _, it := range page.Items {
		kinds = append(kinds, it.Kind)
	}
	want := []string{agent.ItemUser, agent.ItemThinking, agent.ItemTool, agent.ItemResult, agent.ItemText}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("got item kinds %v, want %v", kinds, want)
	}
	// Verify denied worker recorded "You said no" error result.
	srcDenied := transcript.Source{Path: filepath.Join(dir, "ag-1.jsonl"), Kind: "agy", Opts: agent.LineOpts{Cwd: dir}}
	pageDenied, err := transcript.Before(srcDenied, -1, 50)
	if err != nil {
		t.Fatalf("transcript.Before denied: %v", err)
	}
	foundRefused := false
	for _, it := range pageDenied.Items {
		if it.Kind == agent.ItemResult && it.Error && it.Text == "You said no" {
			foundRefused = true
		}
	}
	if !foundRefused {
		t.Fatalf("expected denied tool result 'You said no', got %+v", pageDenied.Items)
	}

	// Verify usage parsing from ACP transcript line.
	raw, _ := os.ReadFile(src.Path)
	var usageCount int
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if call, ok := agent.UsageOf("agy", []byte(line)); ok {
			usageCount++
			if call.Pool != "agy-gemini" || call.Tokens.Input != 1000 || call.Tokens.Output != 200 {
				t.Fatalf("unexpected usage call: %+v", call)
			}
		}
	}
	if usageCount != 1 {
		t.Fatalf("expected 1 usage call, got %d", usageCount)
	}

	// Verify cancel + close + resume.
	if err := cli.SessionCancel(ctx, "sess-1"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := cli.SessionClose(ctx, "sess-1"); err != nil {
		t.Fatalf("close: %v", err)
	}
	rr, err := cli.SessionResume(ctx, SessionResumeParams{SessionID: "sess-1", Cwd: dir})
	if err != nil || rr.SessionID != "sess-1" {
		t.Fatalf("resume: %+v %v", rr, err)
	}
	if len(srv.perms) != n {
		t.Fatalf("expected %d permission decisions, got %d", n, len(srv.perms))
	}
}

func TestClientExitNotification(t *testing.T) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	defer c2sR.Close()
	defer c2sW.Close()

	exited := make(chan struct{}, 1)
	cli := NewPipeClient(c2sW, s2cR, func(error) { exited <- struct{}{} })
	sink := &testSink{exited: make(chan error, 1)}
	cli.BindSession("s1", sink)

	_ = s2cW.Close() // simulate sudden server crash / EOF
	select {
	case <-cli.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("client Done() did not close on server EOF")
	}
	select {
	case <-sink.exited:
	case <-time.After(2 * time.Second):
		t.Fatal("sink.OnExit not called")
	}
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("client onExit not called")
	}
}

func TestCodexAppServerAdapter(t *testing.T) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	defer c2sR.Close()
	defer s2cW.Close()

	// Mock codex app-server responding to initialize, thread/start, turn/start, and approval.
	go func() {
		sc := bufio.NewScanner(c2sR)
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = s2cW.Write(append(b, '\n'))
		}
		permCh := make(chan map[string]string, 1)
		for sc.Scan() {
			var m rpcMessage
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			if m.Method == "" && len(m.ID) > 0 {
				var r map[string]string
				_ = json.Unmarshal(m.Result, &r)
				permCh <- r
				continue
			}
			switch m.Method {
			case "initialize", "model/list":
				send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
			case "thread/start":
				send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"thread": map[string]any{"id": "thr-1"}}})
			case "turn/start":
				send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"turn": map[string]any{"id": "turn-1"}}})
				go func() {
					send(map[string]any{"jsonrpc": "2.0", "id": "ap-1", "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": "thr-1", "itemId": "i1", "command": "go test ./..."}})
					res := <-permCh
					if res["decision"] == "accept" {
						send(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"threadId": "thr-1", "itemId": "m1", "delta": "All tests pass"}})
					}
					send(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "completed"}}})
				}()
			}
		}
	}()

	cli := NewCodexPipeClient(c2sW, s2cR, nil)
	defer cli.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if _, err := cli.Initialize(ctx); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	sr, err := cli.SessionNew(ctx, SessionNewParams{Cwd: t.TempDir()})
	if err != nil || sr.SessionID != "thr-1" {
		t.Fatalf("SessionNew: %+v %v", sr, err)
	}
	sink := &testSink{
		permFn: func(req RequestPermissionParams) PermissionOutcome {
			return PermissionOutcome{Outcome: "selected", OptionID: "accept"}
		},
	}
	cli.BindSession(sr.SessionID, sink)
	res, err := cli.SessionPrompt(ctx, SessionPromptParams{
		SessionID: sr.SessionID,
		Prompt:    []ContentBlock{{Type: "text", Text: "run tests"}},
	})
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("SessionPrompt: %+v %v", res, err)
	}
	if len(sink.updates) == 0 || sink.updates[0].TextContent() != "All tests pass" {
		t.Fatalf("expected streamed message delta, got %+v", sink.updates)
	}
}

func TestParseSamplesAgyUsageAndSessionTurn(t *testing.T) {
	// Test scrubbed fixture docs/samples/acp/agy_usage.json
	usagePath := filepath.Join("..", "..", "..", "docs", "samples", "acp", "agy_usage.json")
	raw, err := os.ReadFile(usagePath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	qs := agent.ParseAgyUsageJSON(raw)
	if len(qs) != 4 {
		t.Fatalf("expected 4 quota buckets, got %d (%+v)", len(qs), qs)
	}
	// Verify scrubbed session_turn.jsonl parses cleanly via SessionUpdateNotification.
	turnPath := filepath.Join("..", "..", "..", "docs", "samples", "acp", "session_turn.jsonl")
	rawTurn, err := os.ReadFile(turnPath)
	if err != nil {
		t.Fatalf("read turn fixture: %v", err)
	}
	tw, err := NewTranscriptWriter(filepath.Join(t.TempDir(), "sample.jsonl"), `C:\Users\user\projects\sample`, "agy-gemini")
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close()
	updates := 0
	for _, line := range strings.Split(strings.TrimSpace(string(rawTurn)), "\n") {
		var msg rpcMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("invalid json line: %v", err)
		}
		if msg.Method == "session/update" {
			var n SessionUpdateNotification
			if err := json.Unmarshal(msg.Params, &n); err != nil {
				t.Fatalf("decode update: %v", err)
			}
			tw.HandleUpdate(n.Update)
			updates++
		}
	}
	tw.EndTurn(&TurnUsage{InputTokens: 15958, OutputTokens: 187, CachedReadTokens: 11375}, "end_turn")
	if updates < 6 {
		t.Fatalf("expected >= 6 session/update fixtures, got %d", updates)
	}
}
