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

const (
	// maxLineBytes caps a single JSON-RPC line at 16 MiB so large diffs or
	// base64 images never stall the reader.
	maxLineBytes = 16 << 20
	clientName   = "tofu"
	clientVer    = "0.30.0"
)

// ErrClosed is returned when a request is sent to a closed ACP client.
var ErrClosed = errors.New("acp client closed")

type rpcResponse struct {
	Result json.RawMessage
	Error  *RPCError
	Err    error
}

// Client is a multiplexed ACP v1 JSON-RPC 2.0 client over stdio.
// One Client process can host many parallel agent sessions simultaneously.
type Client struct {
	stdin  io.WriteCloser
	stdout io.ReadCloser
	cmd    *exec.Cmd

	wmu     sync.Mutex
	mu      sync.Mutex
	nextID  atomic.Int64
	pending map[string]chan rpcResponse
	sinks   map[string]SessionSink
	initRes InitializeResult
	closed  bool
	exitErr error
	done    chan struct{}
	onExit  func(error)
}

// StartProcess launches an ACP server binary (e.g. `agy acp --stdio` or
// `opencode acp`) and attaches a multiplexed Client to its stdio pipes.
func StartProcess(ctx context.Context, binary string, args []string, dir string, env []string, onExit func(error)) (*Client, error) {
	cmd := exec.Command(binary, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("acp stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("acp stdout pipe: %w", err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderrBuf, max: 32 << 10}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", binary, err)
	}
	c := newClient(stdin, stdout, cmd, func(err error) {
		if err != nil && stderrBuf.Len() > 0 {
			err = fmt.Errorf("%w (stderr: %s)", err, strings.TrimSpace(stderrBuf.String()))
		}
		if onExit != nil {
			onExit(err)
		}
	})
	return c, nil
}

// NewPipeClient constructs a Client over arbitrary streams (used in unit tests).
func NewPipeClient(w io.WriteCloser, r io.ReadCloser, onExit func(error)) *Client {
	return newClient(w, r, nil, onExit)
}

func newClient(w io.WriteCloser, r io.ReadCloser, cmd *exec.Cmd, onExit func(error)) *Client {
	c := &Client{
		stdin:   w,
		stdout:  r,
		cmd:     cmd,
		pending: map[string]chan rpcResponse{},
		sinks:   map[string]SessionSink{},
		done:    make(chan struct{}),
		onExit:  onExit,
	}
	go c.readLoop()
	return c
}

func (c *Client) Capabilities() InitializeResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.initRes
}

func (c *Client) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) BindSession(sessionID string, sink SessionSink) {
	if sessionID == "" || sink == nil {
		return
	}
	c.mu.Lock()
	c.sinks[sessionID] = sink
	c.mu.Unlock()
}

func (c *Client) UnbindSession(sessionID string) {
	c.mu.Lock()
	delete(c.sinks, sessionID)
	c.mu.Unlock()
}

func (c *Client) Initialize(ctx context.Context) (InitializeResult, error) {
	var res InitializeResult
	err := c.call(ctx, "initialize", InitializeParams{
		ProtocolVersion:    1,
		ClientCapabilities: map[string]any{},
		ClientInfo:         ClientInfo{Name: clientName, Version: clientVer},
	}, &res)
	if err != nil {
		return res, err
	}
	c.mu.Lock()
	c.initRes = res
	c.mu.Unlock()
	return res, nil
}

func (c *Client) SessionNew(ctx context.Context, p SessionNewParams) (SessionNewResult, error) {
	if p.MCPServers == nil {
		p.MCPServers = []MCPServer{}
	}
	var res SessionNewResult
	err := c.call(ctx, "session/new", p, &res)
	return res, err
}

func (c *Client) SessionResume(ctx context.Context, p SessionResumeParams) (SessionNewResult, error) {
	if p.MCPServers == nil {
		p.MCPServers = []MCPServer{}
	}
	var res SessionNewResult
	err := c.call(ctx, "session/resume", p, &res)
	if err != nil {
		// Fall back to session/load for servers that only implement loadSession.
		var loadRes SessionNewResult
		if loadErr := c.call(ctx, "session/load", p, &loadRes); loadErr == nil {
			if loadRes.SessionID == "" {
				loadRes.SessionID = p.SessionID
			}
			return loadRes, nil
		}
		return res, err
	}
	if res.SessionID == "" {
		res.SessionID = p.SessionID
	}
	return res, nil
}

func (c *Client) SessionClose(ctx context.Context, sessionID string) error {
	return c.call(ctx, "session/close", SessionCloseParams{SessionID: sessionID}, nil)
}

func (c *Client) SessionPrompt(ctx context.Context, p SessionPromptParams) (SessionPromptResult, error) {
	var res SessionPromptResult
	err := c.call(ctx, "session/prompt", p, &res)
	return res, err
}

func (c *Client) SessionCancel(ctx context.Context, sessionID string) error {
	return c.notify("session/cancel", SessionCancelParams{SessionID: sessionID})
}

func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID, value string) ([]ConfigOption, error) {
	var res SessionSetConfigOptionResult
	err := c.call(ctx, "session/set_config_option", SessionSetConfigOptionParams{
		SessionID: sessionID,
		ConfigID:  configID,
		Value:     value,
	}, &res)
	return res.ConfigOptions, err
}

func (c *Client) Close() error {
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

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	id := c.nextID.Add(1)
	idKey := strconv.FormatInt(id, 10)
	ch := make(chan rpcResponse, 1)

	c.mu.Lock()
	if c.closed {
		err := c.exitErr
		c.mu.Unlock()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrClosed, err)
		}
		return ErrClosed
	}
	c.pending[idKey] = ch
	c.mu.Unlock()

	rawParams, err := json.Marshal(params)
	if err != nil {
		c.dropPending(idKey)
		return err
	}
	msg := rpcMessage{
		JSONRPC: "2.0",
		ID:      json.RawMessage(idKey),
		Method:  method,
		Params:  rawParams,
	}
	if err := c.writeMessage(msg); err != nil {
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
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.dropPending(idKey)
		return ctx.Err()
	}
}

func (c *Client) notify(method string, params any) error {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.writeMessage(rpcMessage{
		JSONRPC: "2.0",
		Method:  method,
		Params:  rawParams,
	})
}

func (c *Client) writeMessage(msg rpcMessage) error {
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

func (c *Client) dropPending(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

func (c *Client) readLoop() {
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
	c.finish(readErr)
}

func (c *Client) finish(err error) {
	c.mu.Lock()
	c.closed = true
	c.exitErr = err
	pending := c.pending
	c.pending = map[string]chan rpcResponse{}
	sinks := make([]SessionSink, 0, len(c.sinks))
	for _, s := range c.sinks {
		sinks = append(sinks, s)
	}
	c.mu.Unlock()

	closeErr := ErrClosed
	if err != nil {
		closeErr = fmt.Errorf("%w: %v", ErrClosed, err)
	}
	for _, ch := range pending {
		ch <- rpcResponse{Err: closeErr}
	}
	close(c.done)
	for _, s := range sinks {
		s.OnExit(err)
	}
	if c.onExit != nil {
		c.onExit(err)
	}
}

func (c *Client) handleLine(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		slog.Debug("acp: ignoring non-json stdout line", "err", err)
		return
	}
	// Server -> Client request (has both id and method, e.g. session/request_permission).
	if len(msg.ID) > 0 && msg.Method != "" {
		go c.handleServerRequest(msg)
		return
	}
	// Server -> Client notification (method without id, e.g. session/update).
	if msg.Method != "" {
		c.handleNotification(msg)
		return
	}
	// Response to one of our outgoing calls.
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

func (c *Client) handleNotification(msg rpcMessage) {
	if msg.Method != "session/update" {
		return
	}
	var n SessionUpdateNotification
	if err := json.Unmarshal(msg.Params, &n); err != nil || n.SessionID == "" {
		return
	}
	c.mu.Lock()
	sink := c.sinks[n.SessionID]
	c.mu.Unlock()
	if sink != nil {
		sink.OnUpdate(n.Update)
	}
}

func (c *Client) handleServerRequest(msg rpcMessage) {
	if msg.Method != "session/request_permission" {
		_ = c.writeMessage(rpcMessage{
			JSONRPC: "2.0",
			ID:      msg.ID,
			Error:   &RPCError{Code: -32601, Message: "method not supported by tofu client: " + msg.Method},
		})
		return
	}
	var req RequestPermissionParams
	if err := json.Unmarshal(msg.Params, &req); err != nil {
		_ = c.writeMessage(rpcMessage{
			JSONRPC: "2.0",
			ID:      msg.ID,
			Error:   &RPCError{Code: -32602, Message: "invalid permission params"},
		})
		return
	}
	c.mu.Lock()
	sink := c.sinks[req.SessionID]
	c.mu.Unlock()
	outcome := PermissionOutcome{Outcome: "cancelled"}
	if sink != nil {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-c.done
			cancel()
		}()
		outcome = sink.OnPermission(ctx, req)
		cancel()
	}
	resBytes, _ := json.Marshal(PermissionResponse{Outcome: outcome})
	_ = c.writeMessage(rpcMessage{
		JSONRPC: "2.0",
		ID:      msg.ID,
		Result:  resBytes,
	})
}

func canonicalID(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var unq string
		if json.Unmarshal(raw, &unq) == nil {
			return unq
		}
	}
	return s
}

func readLineLimited(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) <= limit {
			buf = append(buf, chunk...)
		} else if len(buf) < limit {
			buf = append(buf, chunk[:limit-len(buf)]...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		return buf, err
	}
}

type limitedWriter struct {
	w   io.Writer
	max int
	n   int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	rem := l.max - l.n
	if rem <= 0 {
		return len(p), nil
	}
	if len(p) > rem {
		p = p[:rem]
	}
	n, err := l.w.Write(p)
	l.n += n
	return len(p), err
}
