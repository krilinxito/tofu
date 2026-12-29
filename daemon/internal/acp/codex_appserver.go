package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// CodexAppServerClient adapts OpenAI Codex CLI's `codex app-server` JSON-RPC
// stdio protocol (`thread/start`, `thread/resume`, `turn/start`, `turn/interrupt`,
// `item/*`, and approval requests) onto Tofu's unified ACP Driver interface
// (ADR 0037). This gives Codex structured Chat/Reader and UI approvals even when
// `codex-acp` is not installed.
type CodexAppServerClient struct {
	stdin  io.WriteCloser
	stdout io.ReadCloser
	cmd    *exec.Cmd

	wmu     sync.Mutex
	mu      sync.Mutex
	nextID  atomic.Int64
	pending map[string]chan rpcResponse
	sinks   map[string]SessionSink
	turns   map[string]*codexTurnWaiter // threadID -> active turn waiter
	initRes InitializeResult
	closed  bool
	exitErr error
	done    chan struct{}
	onExit  func(error)
}

type codexTurnWaiter struct {
	turnID string
	done   chan SessionPromptResult
}

// StartCodexAppServer starts `codex app-server` and attaches a CodexAppServerClient.
func StartCodexAppServer(ctx context.Context, binary string, dir string, env []string, onExit func(error)) (*CodexAppServerClient, error) {
	cmd := exec.Command(binary, "app-server")
	if dir != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderrBuf, max: 32 << 10}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s app-server: %w", binary, err)
	}
	return newCodexAppServerClient(stdin, stdout, cmd, func(err error) {
		if err != nil && stderrBuf.Len() > 0 {
			err = fmt.Errorf("%w (stderr: %s)", err, strings.TrimSpace(stderrBuf.String()))
		}
		if onExit != nil {
			onExit(err)
		}
	}), nil
}

// NewCodexPipeClient creates a CodexAppServerClient over arbitrary pipes (for tests).
func NewCodexPipeClient(w io.WriteCloser, r io.ReadCloser, onExit func(error)) *CodexAppServerClient {
	return newCodexAppServerClient(w, r, nil, onExit)
}

func newCodexAppServerClient(w io.WriteCloser, r io.ReadCloser, cmd *exec.Cmd, onExit func(error)) *CodexAppServerClient {
	c := &CodexAppServerClient{
		stdin:   w,
		stdout:  r,
		cmd:     cmd,
		pending: map[string]chan rpcResponse{},
		sinks:   map[string]SessionSink{},
		turns:   map[string]*codexTurnWaiter{},
		done:    make(chan struct{}),
		onExit:  onExit,
	}
	go c.readLoop()
	return c
}

func (c *CodexAppServerClient) Capabilities() InitializeResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.initRes
}

func (c *CodexAppServerClient) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *CodexAppServerClient) Done() <-chan struct{} { return c.done }

func (c *CodexAppServerClient) BindSession(sessionID string, sink SessionSink) {
	if sessionID == "" || sink == nil {
		return
	}
	c.mu.Lock()
	c.sinks[sessionID] = sink
	c.mu.Unlock()
}

func (c *CodexAppServerClient) UnbindSession(sessionID string) {
	c.mu.Lock()
	delete(c.sinks, sessionID)
	delete(c.turns, sessionID)
	c.mu.Unlock()
}

func (c *CodexAppServerClient) Initialize(ctx context.Context) (InitializeResult, error) {
	var raw map[string]any
	if err := c.call(ctx, "initialize", map[string]any{
		"clientInfo": map[string]any{"name": clientName, "version": clientVer},
	}, &raw); err != nil {
		return InitializeResult{}, err
	}
	_ = c.notify("initialized", map[string]any{})
	res := InitializeResult{
		ProtocolVersion: 1,
		AgentInfo:       AgentInfo{Name: "Codex App Server", Version: "1"},
		AgentCapabilities: AgentCapabilities{
			LoadSession: true,
		},
	}
	c.mu.Lock()
	c.initRes = res
	c.mu.Unlock()
	return res, nil
}

func (c *CodexAppServerClient) SessionNew(ctx context.Context, p SessionNewParams) (SessionNewResult, error) {
	var out struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		ThreadID string `json:"threadId"`
	}
	if err := c.call(ctx, "thread/start", map[string]any{"cwd": p.Cwd}, &out); err != nil {
		return SessionNewResult{}, err
	}
	id := out.Thread.ID
	if id == "" {
		id = out.ThreadID
	}
	if id == "" {
		return SessionNewResult{}, errors.New("codex app-server returned empty thread id")
	}
	return SessionNewResult{SessionID: id}, nil
}

func (c *CodexAppServerClient) SessionResume(ctx context.Context, p SessionResumeParams) (SessionNewResult, error) {
	var out struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		ThreadID string `json:"threadId"`
	}
	if err := c.call(ctx, "thread/resume", map[string]any{"threadId": p.SessionID, "cwd": p.Cwd}, &out); err != nil {
		return SessionNewResult{}, err
	}
	id := out.Thread.ID
	if id == "" {
		id = out.ThreadID
	}
	if id == "" {
		id = p.SessionID
	}
	return SessionNewResult{SessionID: id}, nil
}

func (c *CodexAppServerClient) SessionClose(ctx context.Context, sessionID string) error {
	_ = c.call(ctx, "thread/archive", map[string]any{"threadId": sessionID}, nil)
	c.UnbindSession(sessionID)
	return nil
}

func (c *CodexAppServerClient) SessionPrompt(ctx context.Context, p SessionPromptParams) (SessionPromptResult, error) {
	var parts []map[string]any
	for _, b := range p.Prompt {
		if b.Type == "text" {
			parts = append(parts, map[string]any{"type": "text", "text": b.Text})
		}
	}
	waiter := &codexTurnWaiter{done: make(chan SessionPromptResult, 1)}
	c.mu.Lock()
	c.turns[p.SessionID] = waiter
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.turns[p.SessionID] == waiter {
			delete(c.turns, p.SessionID)
		}
		c.mu.Unlock()
	}()

	var out struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
		TurnID string `json:"turnId"`
	}
	if err := c.call(ctx, "turn/start", map[string]any{
		"threadId": p.SessionID,
		"input":    parts,
	}, &out); err != nil {
		return SessionPromptResult{}, err
	}
	c.mu.Lock()
	if out.Turn.ID != "" {
		waiter.turnID = out.Turn.ID
	} else {
		waiter.turnID = out.TurnID
	}
	c.mu.Unlock()

	select {
	case res := <-waiter.done:
		return res, nil
	case <-c.done:
		return SessionPromptResult{}, ErrClosed
	case <-ctx.Done():
		return SessionPromptResult{}, ctx.Err()
	}
}

func (c *CodexAppServerClient) SessionCancel(ctx context.Context, sessionID string) error {
	c.mu.Lock()
	w := c.turns[sessionID]
	var turnID string
	if w != nil {
		turnID = w.turnID
	}
	c.mu.Unlock()
	params := map[string]any{"threadId": sessionID}
	if turnID != "" {
		params["turnId"] = turnID
	}
	return c.call(ctx, "turn/interrupt", params, nil)
}

func (c *CodexAppServerClient) SetConfigOption(ctx context.Context, sessionID, configID, value string) ([]ConfigOption, error) {
	// Codex app-server configures model/approval per thread or turn; store via thread/configure if available.
	_ = c.call(ctx, "thread/configure", map[string]any{
		"threadId": sessionID,
		configID:   value,
	}, nil)
	return nil, nil
}

func (c *CodexAppServerClient) Close() error {
	c.mu.Lock()
	already := c.closed
	c.closed = true
	c.mu.Unlock()
	if already {
		return nil
	}
	_ = c.stdin.Close()
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.stdout.Close()
	return nil
}

func (c *CodexAppServerClient) call(ctx context.Context, method string, params any, out any) error {
	id := c.nextID.Add(1)
	idKey := strconv.FormatInt(id, 10)
	ch := make(chan rpcResponse, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	c.pending[idKey] = ch
	c.mu.Unlock()

	rawParams, err := json.Marshal(params)
	if err != nil {
		c.dropPending(idKey)
		return err
	}
	if err := c.writeMessage(rpcMessage{JSONRPC: "2.0", ID: json.RawMessage(idKey), Method: method, Params: rawParams}); err != nil {
		c.dropPending(idKey)
		return err
	}
	select {
	case resp := <-ch:
		if resp.Err != nil {
			return resp.Err
		}
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.dropPending(idKey)
		return ctx.Err()
	}
}

func (c *CodexAppServerClient) notify(method string, params any) error {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.writeMessage(rpcMessage{JSONRPC: "2.0", Method: method, Params: rawParams})
}

func (c *CodexAppServerClient) writeMessage(msg rpcMessage) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.stdin.Write(b)
	return err
}

func (c *CodexAppServerClient) dropPending(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

func (c *CodexAppServerClient) readLoop() {
	var readErr error
	r := bufio.NewReaderSize(c.stdout, 64<<10)
	for {
		line, err := readLineLimited(r, maxLineBytes)
		if len(line) > 0 {
			c.handleLine(line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}
	if c.cmd != nil {
		if waitErr := c.cmd.Wait(); waitErr != nil && readErr == nil {
			readErr = waitErr
		}
	}
	c.mu.Lock()
	c.closed = true
	c.exitErr = readErr
	pending := c.pending
	c.pending = map[string]chan rpcResponse{}
	sinks := make([]SessionSink, 0, len(c.sinks))
	for _, s := range c.sinks {
		sinks = append(sinks, s)
	}
	c.mu.Unlock()
	for _, ch := range pending {
		ch <- rpcResponse{Err: ErrClosed}
	}
	close(c.done)
	for _, s := range sinks {
		s.OnExit(readErr)
	}
	if c.onExit != nil {
		c.onExit(readErr)
	}
}

func (c *CodexAppServerClient) handleLine(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		slog.Debug("codex-appserver: ignoring non-json line", "err", err)
		return
	}
	if len(msg.ID) > 0 && msg.Method != "" {
		go c.handleApprovalRequest(msg)
		return
	}
	if msg.Method != "" {
		c.handleEvent(msg)
		return
	}
	if len(msg.ID) > 0 {
		key := canonicalID(msg.ID)
		c.mu.Lock()
		ch, ok := c.pending[key]
		if ok {
			delete(c.pending, key)
		}
		c.mu.Unlock()
		if ok {
			ch <- rpcResponse{Result: msg.Result, Error: msg.Error}
		}
	}
}

func (c *CodexAppServerClient) handleEvent(msg rpcMessage) {
	var base struct {
		ThreadID string `json:"threadId"`
		Delta    string `json:"delta"`
		ItemID   string `json:"itemId"`
		Item     struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Command string `json:"command"`
			Text    string `json:"text"`
			Output  string `json:"aggregatedOutput"`
			Status  string `json:"status"`
		} `json:"item"`
		Turn struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"turn"`
	}
	if json.Unmarshal(msg.Params, &base) != nil || base.ThreadID == "" {
		return
	}
	c.mu.Lock()
	sink := c.sinks[base.ThreadID]
	waiter := c.turns[base.ThreadID]
	c.mu.Unlock()

	switch msg.Method {
	case "item/agentMessage/delta":
		if sink != nil && base.Delta != "" {
			raw, _ := json.Marshal(map[string]string{"type": "text", "text": base.Delta})
			sink.OnUpdate(SessionUpdate{SessionUpdate: "agent_message_chunk", MessageID: base.ItemID, Content: raw})
		}
	case "item/reasoning/delta", "item/reasoning/summaryTextDelta":
		if sink != nil && base.Delta != "" {
			raw, _ := json.Marshal(map[string]string{"type": "text", "text": base.Delta})
			sink.OnUpdate(SessionUpdate{SessionUpdate: "agent_thought_chunk", MessageID: base.ItemID, Content: raw})
		}
	case "item/started":
		if sink != nil && (base.Item.Type == "commandExecution" || base.Item.Type == "fileChange") {
			kind := "execute"
			name := "command"
			title := base.Item.Command
			if base.Item.Type == "fileChange" {
				kind, name, title = "edit", "edit", "Edit file"
			}
			sink.OnUpdate(SessionUpdate{
				SessionUpdate: "tool_call",
				ToolCallID:    base.Item.ID,
				Name:          name,
				Kind:          kind,
				Status:        "in_progress",
				Title:         title,
			})
		}
	case "item/completed":
		if sink != nil && (base.Item.Type == "commandExecution" || base.Item.Type == "fileChange") {
			outText := base.Item.Output
			raw, _ := json.Marshal([]ToolContentItem{{Type: "text", Text: outText}})
			st := "completed"
			if strings.EqualFold(base.Item.Status, "failed") || strings.EqualFold(base.Item.Status, "declined") {
				st = "failed"
			}
			sink.OnUpdate(SessionUpdate{
				SessionUpdate: "tool_call_update",
				ToolCallID:    base.Item.ID,
				Name:          base.Item.Type,
				Status:        st,
				Content:       raw,
			})
		}
	case "turn/completed":
		if waiter != nil {
			reason := base.Turn.Status
			if reason == "" {
				reason = "end_turn"
			}
			select {
			case waiter.done <- SessionPromptResult{StopReason: reason}:
			default:
			}
		}
	}
}

func (c *CodexAppServerClient) handleApprovalRequest(msg rpcMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		ItemID   string `json:"itemId"`
		Command  string `json:"command"`
		Reason   string `json:"reason"`
	}
	_ = json.Unmarshal(msg.Params, &p)
	c.mu.Lock()
	sink := c.sinks[p.ThreadID]
	c.mu.Unlock()

	decision := "decline"
	if sink != nil {
		title := p.Command
		if title == "" {
			title = p.Reason
		}
		if title == "" {
			title = msg.Method
		}
		req := RequestPermissionParams{
			SessionID: p.ThreadID,
			ToolCall: SessionUpdate{
				ToolCallID: p.ItemID,
				Name:       msg.Method,
				Title:      title,
				Kind:       "execute",
			},
			Options: []PermissionOption{
				{OptionID: "accept", Name: "Allow", Kind: "allow_once"},
				{OptionID: "decline", Name: "Deny", Kind: "reject_once"},
			},
		}
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-c.done
			cancel()
		}()
		out := sink.OnPermission(ctx, req)
		cancel()
		if out.Outcome == "selected" && out.OptionID == "accept" {
			decision = "accept"
		}
	}
	resBytes, _ := json.Marshal(map[string]string{"decision": decision})
	_ = c.writeMessage(rpcMessage{JSONRPC: "2.0", ID: msg.ID, Result: resBytes})
}
