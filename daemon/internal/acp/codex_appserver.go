package acp

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// CodexAppServerClient adapts OpenAI Codex CLI's `codex app-server` JSON-RPC
// stdio protocol (`thread/start`, `thread/resume`, `turn/start`, `turn/interrupt`,
// `item/*`, and approval requests) onto Tofu's unified ACP Driver interface
// (ADR 0037, ADR 0052). This gives Codex structured Chat/Reader and UI approvals
// even when `codex-acp` is not installed.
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
	threads map[string]*codexThread     // what Tofu knows of each open thread
	parents map[string]string           // subagent thread -> the thread that started it
	asks    map[string]context.CancelFunc
	models  []CodexModel
	onQuota func([]agent.Quota)
	initRes InitializeResult
	closed  bool
	exitErr error
	done    chan struct{}
	onExit  func(error)
}

type codexTurnWaiter struct {
	turnID    string
	cancelled bool // asked to stop before its id was known
	done      chan codexTurnEnd
}

type codexTurnEnd struct {
	res SessionPromptResult
	err error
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
		threads: map[string]*codexThread{},
		parents: map[string]string{},
		asks:    map[string]context.CancelFunc{},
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
			LoadSession:        true,
			PromptCapabilities: json.RawMessage(`{"image":true}`),
		},
	}
	c.mu.Lock()
	c.initRes = res
	c.mu.Unlock()
	return res, nil
}

func (c *CodexAppServerClient) SessionNew(ctx context.Context, p SessionNewParams) (SessionNewResult, error) {
	params := map[string]any{"cwd": p.Cwd}
	if cfg := codexMCPConfig(p.MCPServers); cfg != nil {
		params["config"] = cfg
	}
	var out codexThreadResult
	if err := c.call(ctx, "thread/start", params, &out); err != nil {
		return SessionNewResult{}, err
	}
	return c.opened(ctx, out, "")
}

func (c *CodexAppServerClient) SessionResume(ctx context.Context, p SessionResumeParams) (SessionNewResult, error) {
	params := map[string]any{"threadId": p.SessionID, "cwd": p.Cwd, "excludeTurns": true}
	if cfg := codexMCPConfig(p.MCPServers); cfg != nil {
		params["config"] = cfg
	}
	var out codexThreadResult
	err := c.call(ctx, "thread/resume", params, &out)
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) {
		// Tofu used to archive a conversation when its agent ended.
		if c.call(ctx, "thread/unarchive", map[string]any{"threadId": p.SessionID}, nil) == nil {
			err = c.call(ctx, "thread/resume", params, &out)
		}
	}
	if err != nil {
		return SessionNewResult{}, err
	}
	return c.opened(ctx, out, p.SessionID)
}

// opened keeps what a started or resumed thread runs with.
func (c *CodexAppServerClient) opened(ctx context.Context, out codexThreadResult, fallback string) (SessionNewResult, error) {
	id := cmp.Or(out.Thread.ID, out.ThreadID, fallback)
	if id == "" {
		return SessionNewResult{}, errors.New("codex app-server returned empty thread id")
	}
	t := &codexThread{model: out.Model, effort: out.Effort, items: map[string]codexItem{}}
	if out.Sandbox["type"] == "workspaceWrite" {
		t.workspace = out.Sandbox // with the folders the user's configuration adds
	}
	c.mu.Lock()
	c.threads[id] = t
	c.mu.Unlock()
	c.loadModels(ctx)
	return SessionNewResult{SessionID: id, ConfigOptions: c.options(id)}, nil
}

// SessionClose stops a turn in progress and lets go of the thread. Codex keeps
// the conversation, so it can be resumed.
func (c *CodexAppServerClient) SessionClose(ctx context.Context, sessionID string) error {
	c.UnbindSession(sessionID)
	c.mu.Lock()
	t := c.threads[sessionID]
	delete(c.threads, sessionID)
	maps.DeleteFunc(c.parents, func(_, parent string) bool { return parent == sessionID })
	turnID := ""
	if t != nil {
		turnID = t.turnID
	}
	c.mu.Unlock()
	if turnID != "" {
		_ = c.call(ctx, "turn/interrupt", map[string]any{"threadId": sessionID, "turnId": turnID}, nil)
	}
	return c.call(ctx, "thread/unsubscribe", map[string]any{"threadId": sessionID}, nil)
}

func (c *CodexAppServerClient) SessionPrompt(ctx context.Context, p SessionPromptParams) (SessionPromptResult, error) {
	params := c.turnSettings(p.SessionID)
	params["threadId"] = p.SessionID
	params["input"] = codexInput(p.Prompt)

	waiter := &codexTurnWaiter{done: make(chan codexTurnEnd, 1)}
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
	if err := c.call(ctx, "turn/start", params, &out); err != nil {
		return SessionPromptResult{}, err
	}
	c.mu.Lock()
	waiter.turnID = cmp.Or(out.Turn.ID, out.TurnID)
	stop := waiter.cancelled
	c.mu.Unlock()
	if stop {
		_ = c.SessionCancel(ctx, p.SessionID)
	}

	select {
	case end := <-waiter.done:
		return end.res, end.err
	case <-c.done:
		return SessionPromptResult{}, ErrClosed
	case <-ctx.Done():
		return SessionPromptResult{}, ctx.Err()
	}
}

// codexInput turns a prompt into Codex's own input parts.
func codexInput(blocks []ContentBlock) []map[string]any {
	parts := []map[string]any{}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, map[string]any{"type": "text", "text": b.Text, "text_elements": []any{}})
		case "image":
			parts = append(parts, map[string]any{"type": "image", "url": "data:" + b.MimeType + ";base64," + b.Data})
		}
	}
	return parts
}

func (c *CodexAppServerClient) SessionCancel(ctx context.Context, sessionID string) error {
	c.mu.Lock()
	w := c.turns[sessionID]
	if w == nil {
		c.mu.Unlock()
		return nil
	}
	turnID := w.turnID
	w.cancelled = true
	c.mu.Unlock()
	if turnID == "" {
		return nil // SessionPrompt stops it as soon as it has started
	}
	return c.call(ctx, "turn/interrupt", map[string]any{"threadId": sessionID, "turnId": turnID}, nil)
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
		go c.handleRequest(msg)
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
