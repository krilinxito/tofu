package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/usage"
)

const (
	acpInitTimeout     = 15 * time.Second
	acpCallTimeout     = 30 * time.Second
	agyUsageMinRefresh = 60 * time.Second
)

type pendingACPPerm struct {
	prompt agent.Prompt
	req    acp.RequestPermissionParams
	ch     chan acp.PermissionOutcome
}

type queuedACPPrompt struct {
	text string
	raw  string
}

// acpSession tracks one live agent running on a shared multiplexed ACP driver.
type acpSession struct {
	reg       *Registry
	agentID   string
	sessionID string
	kind      string
	cwd       string
	driver    acp.Driver
	tw        *acp.TranscriptWriter

	mu           sync.Mutex
	acpID        string
	systemAppend string
	mcpServers   []acp.MCPServer
	pending      []*pendingACPPerm // open permission requests, oldest first; the UI shows the first
	permSeq      int               // makes each request's dialog id unique
	commands     []store.AgentCommand
	ctxUsed      int64
	ctxSize      int64
	cost         *float64 // USD, of the whole conversation; nil until reported
	turnCancel   context.CancelFunc
	turnActive   bool
	queued       []queuedACPPrompt
	workFrom     time.Time     // since when the model works; zero while it waits for the user
	worked       time.Duration // work not yet estimated
	turnWork     time.Duration // work already estimated in this turn
}

// answerAllLocked gives every open permission request the outcome pick returns
// for it; requests pick skips stay open. Called with s.mu held.
func (s *acpSession) answerAllLocked(pick func(*pendingACPPerm) (acp.PermissionOutcome, bool)) {
	var open []*pendingACPPerm
	for _, p := range s.pending {
		out, ok := pick(p)
		if !ok {
			open = append(open, p)
			continue
		}
		p.ch <- out // buffered, and answered only once: it leaves pending here
	}
	s.pending = open
	s.clockLocked()
}

// clockLocked counts the time the turn worked and goes on counting unless it
// ended or waits for the user. Called with s.mu held.
func (s *acpSession) clockLocked() {
	now := s.reg.d.Now()
	if !s.workFrom.IsZero() {
		s.worked += max(0, now.Sub(s.workFrom))
	}
	s.workFrom = time.Time{}
	if s.turnActive && len(s.pending) == 0 {
		s.workFrom = now
	}
}

// defaultACPRate is the weighted tokens per second assumed for a turn until
// one has ended and shown it. It only matters against other agents' work.
const defaultACPRate = 500

// estimateOpenTurns counts the work of Antigravity turns that haven't ended,
// by how long they worked: their tokens are only reported at the end, and
// until then a rise would land on whoever finished first. Called with r.mu held.
func (r *Registry) estimateOpenTurns(ctx context.Context, now time.Time) {
	for id, s := range r.acpSessions {
		if s.kind != "agy" {
			continue
		}
		s.mu.Lock()
		var d time.Duration
		if s.turnActive {
			s.clockLocked()
			d, s.worked = s.worked, 0
			s.turnWork += d
		}
		s.mu.Unlock()
		if d <= 0 {
			continue
		}
		if a, err := r.d.Store.GetAgent(ctx, id); err == nil {
			rate := r.acpRate
			if rate == 0 {
				rate = defaultACPRate
			}
			r.usage.Estimate(r.poolOf(a), usage.Key{Agent: id}, d.Seconds()*rate, now)
		}
	}
}

// endTurnWork ends the turn's clock and learns how fast it used tokens.
// Called with r.mu held, once the turn's own tokens have been counted.
func (r *Registry) endTurnWork(s *acpSession, u *acp.TurnUsage) {
	if r.usage != nil {
		r.usage.Settle(usage.Key{Agent: s.agentID})
	}
	s.mu.Lock()
	s.clockLocked()
	d := s.turnWork + s.worked
	s.worked, s.turnWork = 0, 0
	s.mu.Unlock()
	if s.kind != "agy" || u == nil || d < time.Second {
		return
	}
	t := agent.Tokens{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CachedReadTokens, CacheWrite: u.CachedWriteTokens}
	if rate := t.Weight() / d.Seconds(); r.acpRate == 0 {
		r.acpRate = rate
	} else {
		r.acpRate = 0.7*r.acpRate + 0.3*rate
	}
}

func cancelPerm(*pendingACPPerm) (acp.PermissionOutcome, bool) {
	return acp.PermissionOutcome{Outcome: "cancelled"}, true
}

func (r *Registry) wantACP(kind string) bool {
	if kind != "agy" && kind != "opencode" && kind != "codex" {
		return false
	}
	if r.d.Runtime == nil {
		return false
	}
	return r.d.Runtime().ForKind(kind) == settings.RuntimeACP
}

// ensureACPDriver returns the shared multiplexed ACP driver for kind, starting
// it lazily on first use. Must be called without blocking callbacks on r.mu.
func (r *Registry) ensureACPDriver(ctx context.Context, kind string) (acp.Driver, error) {
	r.acpDriverMu.Lock()
	defer r.acpDriverMu.Unlock()

	if drv, ok := r.acpDrivers[kind]; ok && drv != nil && drv.Alive() {
		return drv, nil
	}
	var (
		drv acp.Driver
		err error
	)
	if r.d.StartACP != nil {
		drv, err = r.d.StartACP(ctx, kind)
	} else {
		drv, err = r.spawnACPDriver(ctx, kind)
	}
	if err != nil {
		return nil, err
	}
	initCtx, cancel := context.WithTimeout(ctx, acpInitTimeout)
	defer cancel()
	if _, err := drv.Initialize(initCtx); err != nil {
		_ = drv.Close()
		return nil, fmt.Errorf("acp initialize %s: %w", kind, err)
	}
	r.acpDrivers[kind] = drv
	return drv, nil
}

func (r *Registry) spawnACPDriver(ctx context.Context, kind string) (acp.Driver, error) {
	rawCmd, _ := r.commandFor(kind)
	cmdStr := strings.TrimSpace(rawCmd)
	if cmdStr == "" {
		return nil, fmt.Errorf("no command configured for %s", kind)
	}
	binary := stripShellQuotes(cmdStr)
	onExit := func(err error) {
		r.acpDriverMu.Lock()
		delete(r.acpDrivers, kind)
		r.acpDriverMu.Unlock()
		if err != nil {
			slog.Warn("acp driver exited", "kind", kind, "err", err)
		}
	}
	switch kind {
	case "agy":
		return acp.StartProcess(ctx, binary, []string{"acp", "--stdio"}, "", nil, onExit)
	case "opencode":
		return acp.StartProcess(ctx, binary, []string{"acp"}, r.acpDriverDir(), nil, onExit)
	case "codex":
		if p, err := exec.LookPath("codex-acp"); err == nil && p != "" {
			return acp.StartProcess(ctx, p, nil, "", nil, onExit)
		}
		drv, err := acp.StartCodexAppServer(ctx, binary, "", nil, onExit)
		if err != nil {
			return nil, err
		}
		drv.OnQuota(func(qs []agent.Quota) { r.heardQuota(context.Background(), qs) })
		return drv, nil
	default:
		return nil, fmt.Errorf("unsupported acp kind %q", kind)
	}
}

func stripShellQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return s[1 : len(s)-1]
	}
	return s
}

func (r *Registry) acpTranscriptDir() string {
	if r.d.DataDir != "" {
		return filepath.Join(r.d.DataDir, "acp-transcripts")
	}
	return filepath.Join(os.TempDir(), "tofu-acp-transcripts")
}

func (r *Registry) acpMCPServers(a store.Agent, projID, teamKey string) []acp.MCPServer {
	if r.d.TofuExe == "" || a.Kind == "shell" {
		return nil
	}
	env := []acp.EnvVar{
		{Name: "TOFU_SESSION_ID", Value: a.SessionID},
		{Name: "TOFU_AGENT_ID", Value: a.ID},
		{Name: "TOFU_DEVICE", Value: r.d.Device},
		{Name: "TOFU_PROJECT", Value: projID},
		{Name: "TOFU_API", Value: r.d.APIURL},
	}
	if a.Kind == "opencode" { // the same for all of them, or they'd replace each other's (agentKey)
		env = []acp.EnvVar{{Name: "TOFU_DEVICE", Value: r.d.Device}, {Name: "TOFU_API", Value: r.d.APIURL}}
	}
	if teamKey != "" {
		env = append(env, acp.EnvVar{Name: "TOFU_TEAM_KEY", Value: teamKey})
	}
	return []acp.MCPServer{{
		Name:    "tofu",
		Command: r.d.TofuExe,
		Args:    []string{"mcp"},
		Env:     env,
		Allowed: freeTools(),
	}}
}

// startACPLocked creates an ACP session on the shared multiplexed driver for
// a.Kind. Called with r.mu held. On failure, callers may transparently fall
// back to startLocked (PTY).
func (r *Registry) startACPLocked(ctx context.Context, a store.Agent, proj store.Project, o AddOpts) (store.Agent, error) {
	drv, err := r.ensureACPDriver(ctx, a.Kind)
	if err != nil {
		return a, err
	}
	key := r.agentKey(a.Kind)
	a.TeamKey = hashKey(key)
	mcpServers := r.acpMCPServers(a, proj.ID, key)

	params := acp.SessionNewParams{
		Cwd:        a.Cwd,
		MCPServers: mcpServers,
	}
	sysAppend := ""
	if a.Kind == "agy" && o.Brief != "" && drv.Capabilities().AgentCapabilities.SupportsSystemPromptAppend() {
		sysAppend = strings.TrimSpace(o.Brief)
		params.WithAntigravitySystemPromptAppend(sysAppend)
	}
	callCtx, cancel := context.WithTimeout(ctx, acpCallTimeout)
	defer cancel()

	res, err := drv.SessionNew(callCtx, params)
	if err != nil {
		return a, fmt.Errorf("acp session/new %s: %w", a.Kind, err)
	}

	// Apply initial model, thought_level, and mode in ~20-60 ms.
	opts := applyACPConfig(callCtx, drv, res.SessionID, a.Kind, o.Model, o.Effort, o.Mode)
	if len(opts) == 0 {
		opts = res.ConfigOptions
	}

	pool := acpPoolFor(a.Kind, o.Model)
	tPath := filepath.Join(r.acpTranscriptDir(), a.ID+".jsonl")
	tw, err := acp.NewTranscriptWriter(tPath, a.Cwd, pool)
	if err != nil {
		_ = drv.SessionClose(callCtx, res.SessionID)
		return a, fmt.Errorf("acp transcript: %w", err)
	}

	s := &acpSession{
		reg:          r,
		agentID:      a.ID,
		sessionID:    a.SessionID,
		kind:         a.Kind,
		cwd:          a.Cwd,
		driver:       drv,
		tw:           tw,
		acpID:        res.SessionID,
		systemAppend: sysAppend,
		mcpServers:   mcpServers,
	}
	r.acpSessions[a.ID] = s
	drv.BindSession(res.SessionID, s)
	r.updateACPRunningFromOptions(a.ID, opts)
	if o.Mode != "" {
		a.Mode = o.Mode
		r.agentModes.Store(a.ID, o.Mode)
	}

	a.Runtime = settings.RuntimeACP
	a.Conversation = res.SessionID
	a.Transcript = tPath
	a.State = StateIdle
	a.MuxPane = "acp"
	a.UpdatedAt = r.d.Now().Unix()

	// If role brief went cleanly into systemPrompt.append, don't duplicate it in visible chat!
	if sysAppend != "" && a.Task != "" {
		r.tasks[a.ID] = a.Task
	}

	if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
		drv.UnbindSession(res.SessionID)
		_ = tw.Close()
		delete(r.acpSessions, a.ID)
		return a, err
	}
	if err := r.syncSessionLocked(ctx, a.SessionID); err != nil {
		return a, err
	}
	// Ready immediately — deliver any queued task without waiting for hooks!
	r.giveTask(a)
	return a, nil
}

// resumeACPLocked resumes a previously ended ACP agent via session/resume (or
// session/load), preserving its transcript file and conversation history.
func (r *Registry) resumeACPLocked(ctx context.Context, a store.Agent, proj store.Project, mode string) (store.Agent, error) {
	drv, err := r.ensureACPDriver(ctx, a.Kind)
	if err != nil {
		return a, err
	}
	key := r.agentKey(a.Kind)
	a.TeamKey = hashKey(key)
	mcpServers := r.acpMCPServers(a, proj.ID, key)

	callCtx, cancel := context.WithTimeout(ctx, acpCallTimeout)
	defer cancel()
	res, err := drv.SessionResume(callCtx, acp.SessionResumeParams{
		SessionID:  a.Conversation,
		Cwd:        a.Cwd,
		MCPServers: mcpServers,
	})
	if err != nil {
		return a, fmt.Errorf("acp session/resume %s: %w", a.Kind, err)
	}
	opts := applyACPConfig(callCtx, drv, res.SessionID, a.Kind, a.Model, a.Effort, mode)
	if len(opts) == 0 {
		opts = res.ConfigOptions
	}

	tPath := a.Transcript
	if tPath == "" {
		tPath = filepath.Join(r.acpTranscriptDir(), a.ID+".jsonl")
	}
	tw, err := acp.NewTranscriptWriter(tPath, a.Cwd, acpPoolFor(a.Kind, a.Model))
	if err != nil {
		return a, err
	}

	s := &acpSession{
		reg:        r,
		agentID:    a.ID,
		sessionID:  a.SessionID,
		kind:       a.Kind,
		cwd:        a.Cwd,
		driver:     drv,
		tw:         tw,
		acpID:      res.SessionID,
		mcpServers: mcpServers,
	}
	r.acpSessions[a.ID] = s
	drv.BindSession(res.SessionID, s)
	r.updateACPRunningFromOptions(a.ID, opts)
	if mode != "" {
		a.Mode = mode
		r.agentModes.Store(a.ID, mode)
	}

	a.Runtime = settings.RuntimeACP
	a.Conversation = res.SessionID
	a.Transcript = tPath
	a.State = StateIdle
	a.EndedAt = 0
	a.MuxPane = "acp"
	a.Attention = false
	a.UpdatedAt = r.d.Now().Unix()

	if err := r.d.Store.UpdateAgent(ctx, a); err != nil {
		return a, err
	}
	if err := r.syncSessionLocked(ctx, a.SessionID); err != nil {
		return a, err
	}
	return a, nil
}

// freshACPLocked resets an ACP agent's conversation in ~50 ms via session/close
// + session/new, keeping systemPrompt.append and mcpServers intact.
func (r *Registry) freshACPLocked(ctx context.Context, a store.Agent) (store.Agent, error) {
	s := r.acpSessions[a.ID]
	if s == nil {
		return a, fmt.Errorf("%w: acp session not active", errs.Conflict)
	}
	s.mu.Lock()
	oldID := s.acpID
	sysAppend := s.systemAppend
	mcpServers := s.mcpServers
	drv := s.driver
	s.mu.Unlock()

	callCtx, cancel := context.WithTimeout(ctx, acpCallTimeout)
	defer cancel()
	drv.UnbindSession(oldID)
	_ = drv.SessionClose(callCtx, oldID)

	params := acp.SessionNewParams{Cwd: a.Cwd, MCPServers: mcpServers}
	if sysAppend != "" && a.Kind == "agy" {
		params.WithAntigravitySystemPromptAppend(sysAppend)
	}
	res, err := drv.SessionNew(callCtx, params)
	if err != nil {
		return a, fmt.Errorf("acp fresh session/new: %w", err)
	}
	mode := ""
	if m, ok := r.agentModes.Load(a.ID); ok {
		mode = m.(string)
	}
	applyACPConfig(callCtx, drv, res.SessionID, a.Kind, a.Model, a.Effort, mode)

	s.mu.Lock()
	s.acpID = res.SessionID
	s.ctxUsed = 0
	s.cost, a.CostConv = nil, 0
	s.queued = nil
	s.mu.Unlock()
	drv.BindSession(res.SessionID, s)

	// Start a fresh transcript file so the reader resets cleanly on conversation switch.
	newPath := filepath.Join(r.acpTranscriptDir(), a.ID+"-"+Short(NewULID(r.d.Now()))+".jsonl")
	tw, err := acp.NewTranscriptWriter(newPath, a.Cwd, acpPoolFor(a.Kind, a.Model))
	if err == nil {
		_ = s.tw.Close()
		s.tw = tw
		a.Transcript = newPath
	}
	a.Conversation = res.SessionID
	a.State = StateIdle
	a.UpdatedAt = r.d.Now().Unix()
	_ = r.d.Store.UpdateAgent(ctx, a)
	return a, nil
}

// killACPLocked terminates an ACP agent's logical session without touching
// sibling sessions running on the same multiplexed driver.
func (r *Registry) killACPLocked(ctx context.Context, a store.Agent) {
	s, ok := r.acpSessions[a.ID]
	if !ok {
		return
	}
	delete(r.acpSessions, a.ID)
	s.mu.Lock()
	acpID := s.acpID
	s.answerAllLocked(cancelPerm)
	if s.turnCancel != nil {
		s.turnCancel()
	}
	s.queued = nil
	s.mu.Unlock()

	s.driver.UnbindSession(acpID)
	go func() {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.driver.SessionClose(cctx, acpID)
	}()
	_ = s.tw.Close()
}

// releaseIdleACPDriver closes the shared multiplexed ACP driver for kind when
// zero live ACP sessions of that kind remain. On Windows, OpenCode's ACP
// service keeps directory/watcher handles on worktrees even after session/close,
// which causes git worktree remove to fail with Permission denied until the
// idle process exits; the next session lazily starts a fresh driver.
func (r *Registry) releaseIdleACPDriver(kind string) {
	r.mu.Lock()
	active := false
	for _, s := range r.acpSessions {
		if s.kind == kind {
			active = true
			break
		}
	}
	var drv acp.Driver
	if !active {
		r.acpDriverMu.Lock()
		drv = r.acpDrivers[kind]
		if drv != nil {
			delete(r.acpDrivers, kind)
		}
		r.acpDriverMu.Unlock()
	}
	r.mu.Unlock()
	if drv == nil {
		return
	}
	_ = drv.Close()
	select {
	case <-drv.Done():
	case <-time.After(1500 * time.Millisecond):
	}
}

func (r *Registry) acpDriverDir() string {
	if r.d.DataDir != "" {
		if fi, err := os.Stat(r.d.DataDir); err == nil && fi.IsDir() {
			return r.d.DataDir
		}
	}
	return os.TempDir()
}

// CloseACP shuts down all open ACP transcript writers and multiplexed drivers
// (called on daemon shutdown or test cleanup; never touches psmux/tmux).
func (r *Registry) CloseACP() {
	r.acpClosing.Store(true)
	r.agyUsageMu.Lock()
	if r.agyTimer != nil {
		r.agyTimer.Stop()
		r.agyTimer = nil
	}
	r.agyUsageMu.Unlock()
	r.mu.Lock()
	for id, s := range r.acpSessions {
		_ = s.tw.Close()
		delete(r.acpSessions, id)
	}
	r.mu.Unlock()
	r.acpDriverMu.Lock()
	for k, d := range r.acpDrivers {
		_ = d.Close()
		delete(r.acpDrivers, k)
	}
	r.acpDriverMu.Unlock()
}

// inputACP sends a user prompt to a live ACP agent asynchronously.
func (r *Registry) inputACP(ctx context.Context, a store.Agent, text, rawText string, submit bool) error {
	if !submit {
		return nil // ACP has no interactive pre-submit line buffer
	}
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	if s == nil {
		return fmt.Errorf("%w: acp session is no longer running", errs.Conflict)
	}
	s.mu.Lock()
	if len(s.pending) > 0 {
		s.mu.Unlock()
		return fmt.Errorf("%w: the agent is waiting for an answer", errs.Conflict)
	}
	if s.turnActive {
		s.queued = append(s.queued, queuedACPPrompt{text: text, raw: rawText})
		s.mu.Unlock()
		return nil
	}
	acpID := s.acpID
	turnCtx, turnCancel := context.WithCancel(context.Background())
	s.turnActive = true
	s.turnCancel = turnCancel
	s.worked, s.turnWork = 0, 0
	s.clockLocked()
	s.mu.Unlock()
	if a.Kind == "agy" {
		r.requestAgyUsage()
	}

	r.captureTurnCheckpoint(ctx, a, rawText)
	payload := buildACPPromptBlocks(a.Cwd, text, s.driver.Capabilities().AgentCapabilities)
	_ = s.tw.WriteUser(text, payload.ImagePaths, payload.FileCount)

	// Mark working immediately.
	r.mu.Lock()
	if cur, err := r.d.Store.GetAgent(ctx, a.ID); err == nil && cur.EndedAt == 0 {
		old := cur
		cur.State = StateWorking
		cur.Attention = false
		cur.UpdatedAt = r.d.Now().Unix()
		r.syncTurnBase(ctx, cur.ID, old.State, StateWorking)
		if t, err := r.trackOf(ctx, cur); err == nil {
			t.base = StateWorking
			_ = r.saveObserved(ctx, old, cur, t, false, true)
		}
	}
	r.mu.Unlock()

	go func() {
		defer func() {
			turnCancel()
		}()
		for {
			res, err := s.driver.SessionPrompt(turnCtx, acp.SessionPromptParams{
				SessionID: acpID,
				Prompt:    payload.Blocks,
			})
			if r.acpClosing.Load() {
				return // still "working" in the store: the next daemon says the turn was cut
			}

			bg := context.Background()
			cancelled := errors.Is(err, context.Canceled) || strings.EqualFold(res.StopReason, "cancelled") || strings.EqualFold(res.StopReason, "canceled")
			if err != nil {
				if errors.Is(err, context.Canceled) {
					s.tw.EndTurn(nil, "cancelled")
				} else {
					_ = s.tw.WriteNote("ACP turn error: "+err.Error(), true)
					s.tw.EndTurn(nil, "error")
				}
			} else {
				s.tw.EndTurn(res.Usage, res.StopReason)
			}

			r.mu.Lock()
			r.waitingCmd.Delete(a.ID)
			cur, gerr := r.d.Store.GetAgent(bg, a.ID)
			stoppedOrEnded := gerr != nil || cur.EndedAt != 0 || cur.Stopped
			if gerr == nil && cur.EndedAt == 0 {
				r.saveCost(bg, s, &cur)
				_ = r.scanAgent(bg, cur, r.d.Now())
				if updated, uerr := r.d.Store.GetAgent(bg, a.ID); uerr == nil {
					cur = updated
					stoppedOrEnded = cur.EndedAt != 0 || cur.Stopped
				}
			}
			r.endTurnWork(s, res.Usage)
			r.mu.Unlock()
			if a.Kind == "agy" {
				r.requestAgyUsage()
			}

			var next queuedACPPrompt
			s.mu.Lock()
			if err == nil && !cancelled && !stoppedOrEnded && len(s.queued) > 0 {
				next = s.queued[0]
				s.queued = s.queued[1:]
				turnCancel()
				turnCtx, turnCancel = context.WithCancel(context.Background())
				s.turnCancel = turnCancel
				acpID = s.acpID
			} else {
				if err != nil || cancelled || stoppedOrEnded {
					s.queued = nil
				}
				s.turnActive = false
				s.turnCancel = nil
				s.clockLocked()
				s.worked = 0
			}
			s.mu.Unlock()

			if next.text != "" {
				r.captureTurnCheckpoint(bg, cur, next.raw)
				payload = buildACPPromptBlocks(a.Cwd, next.text, s.driver.Capabilities().AgentCapabilities)
				_ = s.tw.WriteUser(next.text, payload.ImagePaths, payload.FileCount)
				continue
			}

			r.mu.Lock()
			cur, gerr = r.d.Store.GetAgent(bg, a.ID)
			if gerr == nil && cur.EndedAt == 0 {
				old := cur
				nextState := StateIdle
				if err != nil && !errors.Is(err, context.Canceled) {
					nextState = StateError
				}
				cur.State = nextState
				cur.Attention = nextState == StateIdle || nextState == StateError
				cur.UpdatedAt = r.d.Now().Unix()
				r.syncTurnBase(bg, cur.ID, old.State, nextState)
				if t, terr := r.trackOf(bg, cur); terr == nil {
					t.base, t.cmd = nextState, ""
					t.resolveOwner("")
					_ = r.saveObserved(bg, old, cur, t, false, true)
				}
				_ = r.scanAgent(bg, cur, r.d.Now())
			}
			r.mu.Unlock()
			return
		}
	}()
	return nil
}

// saveCost adds what the turn cost to its agent. The agent reports its whole
// conversation's cost, so only the rise counts. Called with r.mu held.
func (r *Registry) saveCost(ctx context.Context, s *acpSession, a *store.Agent) {
	s.mu.Lock()
	cost := s.cost
	s.mu.Unlock()
	if cost == nil || *cost == a.CostConv {
		return
	}
	rise := *cost - a.CostConv
	if rise < 0 { // it started counting again
		rise = *cost
	}
	a.CostUSD, a.CostConv = a.CostUSD+rise, *cost
	if err := r.d.Store.UpdateAgent(ctx, *a); err != nil {
		slog.Warn("saving an agent's cost", "agent", a.ID, "err", err)
	}
}

// cancelACP interrupts the active turn and any open permission dialog on an
// ACP agent. Must be called without r.mu; see cancelACPLocked.
func (r *Registry) cancelACP(ctx context.Context, a store.Agent) error {
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	if s == nil {
		return nil
	}
	return s.driver.SessionCancel(ctx, s.dropWork())
}

// cancelACPLocked is cancelACP for callers that hold r.mu: the driver is told
// in the background, so a slow agent never blocks the registry.
func (r *Registry) cancelACPLocked(a store.Agent) {
	s := r.acpSessions[a.ID]
	if s == nil {
		return
	}
	acpID := s.dropWork()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), acpCallTimeout)
		defer cancel()
		if err := s.driver.SessionCancel(ctx, acpID); err != nil {
			slog.Warn("cancelling an acp agent's turn", "agent", a.ID, "err", err)
		}
	}()
}

// dropWork forgets queued messages, cancels open permission requests and
// returns the ACP session to cancel.
func (s *acpSession) dropWork() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queued = nil
	s.answerAllLocked(cancelPerm)
	return s.acpID
}

// promptACP returns the open ACP permission dialog for a, if any.
func (r *Registry) promptACP(a store.Agent) (agent.Prompt, bool) {
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	if s == nil {
		return agent.Prompt{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return agent.Prompt{}, false
	}
	return s.pending[0].prompt, true
}

// answerACP resolves an open ACP permission dialog without screen scraping and
// returns the next one, if the agent asked for several at once.
func (r *Registry) answerACP(ctx context.Context, a store.Agent, ans Answer) (*agent.Prompt, error) {
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	if s == nil {
		return nil, errDialogChanged
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 || s.pending[0].prompt.ID != ans.ID {
		return nil, errDialogChanged
	}
	p := s.pending[0]
	var outcome acp.PermissionOutcome
	if ans.Cancel {
		outcome = acp.PermissionOutcome{Outcome: "cancelled"}
	} else {
		if ans.Option < 0 || ans.Option >= len(p.req.Options) {
			return nil, fmt.Errorf("%w: no such option", errs.BadRequest)
		}
		outcome = acp.PermissionOutcome{
			Outcome:  "selected",
			OptionID: p.req.Options[ans.Option].OptionID,
		}
	}
	s.pending = s.pending[1:]
	s.clockLocked()
	p.ch <- outcome
	if len(s.pending) > 0 {
		next := s.pending[0].prompt
		return &next, nil
	}
	return nil, nil
}

// setACPConfigLocked applies hot model / effort / mode changes on a live ACP
// agent via session/set_config_option without restarting or losing context.
func (r *Registry) setACPConfigLocked(ctx context.Context, a *store.Agent, model, effort, mode *string) error {
	s := r.acpSessions[a.ID]
	if s == nil {
		return fmt.Errorf("%w: acp session not active", errs.Conflict)
	}
	s.mu.Lock()
	acpID := s.acpID
	drv := s.driver
	s.mu.Unlock()

	nextModel := a.Model
	if model != nil {
		nextModel = strings.TrimSpace(*model)
	}
	nextEffort := a.Effort
	if effort != nil {
		nextEffort = strings.TrimSpace(*effort)
	}
	nextMode := ""
	if m, ok := r.agentModes.Load(a.ID); ok {
		nextMode = m.(string)
	}
	if mode != nil {
		nextMode = strings.TrimSpace(*mode)
	}
	if err := checkSpec(a.Kind, nextModel, nextEffort, nextMode); err != nil {
		return err
	}

	callCtx, cancel := context.WithTimeout(ctx, acpCallTimeout)
	defer cancel()
	sendMode := nextMode
	if (a.Kind == "opencode" || a.Kind == "codex") && mode != nil && nextMode == "" {
		sendMode = "default" // out of the mode it was in
	}
	opts := applyACPConfig(callCtx, drv, acpID, a.Kind, nextModel, nextEffort, sendMode)

	a.Model = nextModel
	a.Effort = specEffort(a.Kind, nextModel, nextEffort)
	a.Mode = nextMode
	if nextMode != "" {
		r.agentModes.Store(a.ID, nextMode)
	} else if mode != nil {
		r.agentModes.Delete(a.ID)
	}
	// If switched into Turbo/bypass while permission prompts are already open,
	// immediately auto-approve them so the agent resumes without waiting.
	if nextMode == "bypass" {
		s.mu.Lock()
		s.answerAllLocked(func(p *pendingACPPerm) (acp.PermissionOutcome, bool) {
			id := pickAllowOption(p.req.Options)
			return acp.PermissionOutcome{Outcome: "selected", OptionID: id}, id != ""
		})
		s.mu.Unlock()
	}
	if s.tw != nil {
		s.tw.SetPool(acpPoolFor(a.Kind, nextModel))
	}
	if len(opts) > 0 {
		r.updateACPRunningFromOptions(a.ID, opts)
	} else if nextModel != "" || nextEffort != "" {
		r.running.Store(a.ID, store.Running{Model: clip(nextModel, 60), Effort: clip(nextEffort, 20)})
	}
	return nil
}

// --- acp.SessionSink implementation ---

func (s *acpSession) OnUpdate(u acp.SessionUpdate) {
	s.tw.HandleUpdate(u)
	switch u.SessionUpdate {
	case "usage_update":
		s.mu.Lock()
		if u.Used > 0 {
			s.ctxUsed = u.Used
		}
		if u.Size > 0 {
			s.ctxSize = u.Size
		}
		if u.Cost != nil && u.Cost.Currency == "USD" {
			s.cost = &u.Cost.Amount
		}
		s.mu.Unlock()
		if u.Size > 0 {
			s.reg.windows.Store(s.agentID, u.Size)
		}
	case "available_commands_update":
		cmds := make([]store.AgentCommand, 0, len(u.AvailableCommands))
		for _, c := range u.AvailableCommands {
			cmds = append(cmds, store.AgentCommand{Name: c.Name, Description: c.Description})
		}
		s.mu.Lock()
		s.commands = cmds
		s.mu.Unlock()
	case "config_option_update":
		s.reg.updateACPRunningFromOptions(s.agentID, u.ConfigOptions)
	case "tool_call":
		if label := acpWaitLabel(u); label != "" {
			s.reg.waitingCmd.Store(s.agentID, clip(label, 60))
			s.reg.publish(context.Background(), EventUpdated, s.sessionID)
		}
	case "tool_call_update":
		st := strings.ToLower(u.Status)
		if st == "completed" || st == "failed" || st == "cancelled" || st == "canceled" {
			s.reg.waitingCmd.Delete(s.agentID)
			s.reg.publish(context.Background(), EventUpdated, s.sessionID)
		}
	}
}

func (s *acpSession) isBypassActive() bool {
	if m, ok := s.reg.agentModes.Load(s.agentID); ok {
		if str, _ := m.(string); str != "" {
			return str == "bypass"
		}
	}
	bg := context.Background()
	a, err := s.reg.d.Store.GetAgent(bg, s.agentID)
	if err != nil {
		return false
	}
	eff := s.reg.modeOf(bg, a)
	if eff != "" {
		s.reg.agentModes.Store(s.agentID, eff)
	}
	return eff == "bypass"
}

func (s *acpSession) OnPermission(ctx context.Context, req acp.RequestPermissionParams) acp.PermissionOutcome {
	// Per-session Turbo/bypass check: auto-approve in < 1 ms even while other
	// sessions in the same multiplexed process remain interactive (ADR 0037).
	if s.isBypassActive() {
		if id := pickAllowOption(req.Options); id != "" {
			return acp.PermissionOutcome{Outcome: "selected", OptionID: id}
		}
	}

	if s.ownToolAllowed(req) {
		if id := allowOnce(req.Options); id != "" {
			return acp.PermissionOutcome{Outcome: "selected", OptionID: id}
		}
	}

	prompt := acpPermissionToPrompt(req)
	ch := make(chan acp.PermissionOutcome, 1)
	s.mu.Lock()
	s.permSeq++
	prompt.ID = fmt.Sprintf("%s-%d", prompt.ID, s.permSeq)
	s.pending = append(s.pending, &pendingACPPerm{prompt: prompt, req: req, ch: ch})
	s.clockLocked()
	s.mu.Unlock()

	bg := context.Background()
	s.reg.mu.Lock()
	if cur, err := s.reg.d.Store.GetAgent(bg, s.agentID); err == nil && cur.EndedAt == 0 {
		old := cur
		cur.State = StateNeedsInput
		cur.Attention = true
		cur.UpdatedAt = s.reg.d.Now().Unix()
		if t, terr := s.reg.trackOf(bg, cur); terr == nil {
			t.waits[wait{"", "acp"}] = true
			_ = s.reg.saveObserved(bg, old, cur, t, false, true)
		}
	}
	s.reg.mu.Unlock()

	var outcome acp.PermissionOutcome
	select {
	case outcome = <-ch:
	case <-ctx.Done():
		outcome = acp.PermissionOutcome{Outcome: "cancelled"}
	}

	s.mu.Lock()
	s.pending = slices.DeleteFunc(s.pending, func(p *pendingACPPerm) bool { return p.ch == ch })
	s.clockLocked()
	s.mu.Unlock()

	s.reg.mu.Lock()
	s.mu.Lock()
	more := len(s.pending) > 0
	s.mu.Unlock()
	if more { // still waiting for the user, now with the next dialog
		s.reg.publish(bg, EventUpdated, s.sessionID)
		s.reg.mu.Unlock()
		return outcome
	}
	if cur, err := s.reg.d.Store.GetAgent(bg, s.agentID); err == nil && cur.EndedAt == 0 {
		old := cur
		cur.State = StateWorking
		cur.Attention = false
		cur.UpdatedAt = s.reg.d.Now().Unix()
		if t, terr := s.reg.trackOf(bg, cur); terr == nil {
			t.resolve("", "acp")
			t.base = StateWorking
			_ = s.reg.saveObserved(bg, old, cur, t, false, true)
		}
	}
	s.reg.mu.Unlock()

	return outcome
}

func (s *acpSession) OnExit(err error) {
	go func() {
		bg := context.Background()
		s.reg.mu.Lock()
		defer s.reg.mu.Unlock()
		if s.reg.acpClosing.Load() || s.reg.acpSessions[s.agentID] != s {
			return
		}
		delete(s.reg.acpSessions, s.agentID)
		_ = s.tw.Close()
		cur, gerr := s.reg.d.Store.GetAgent(bg, s.agentID)
		if gerr != nil || cur.EndedAt != 0 {
			return
		}
		wasActive := cur.State == StateWorking || cur.State == StateNeedsInput || s.reg.hasOpenHandoffLocked(cur.ID)
		prev := cur
		_ = s.reg.endAgent(bg, &cur)
		_ = s.reg.syncSessionLocked(bg, cur.SessionID)
		s.reg.publish(bg, EventUpdated, cur.SessionID)
		if wasActive {
			s.reg.maybeAutoRelayLocked(bg, prev, "error", "acp process exited unexpectedly")
		}
	}()
}

// --- helpers ---

func applyACPConfig(ctx context.Context, drv acp.Driver, sid, kind, model, effort, mode string) []acp.ConfigOption {
	var last []acp.ConfigOption
	if model != "" {
		baseModel, fixedEff := splitAgyModelEffort(kind, model)
		if opts, err := drv.SetConfigOption(ctx, sid, "model", baseModel); err == nil && len(opts) > 0 {
			last = opts
		}
		if effort == "" && fixedEff != "" {
			effort = fixedEff
		}
	}
	if effort != "" && effort != "none" {
		if opts, err := drv.SetConfigOption(ctx, sid, effortOption(kind), effort); err == nil && len(opts) > 0 {
			last = opts
		}
	}
	if mode != "" {
		acpMode := mode
		if mode == "bypass" {
			acpMode = "auto" // Tofu auto-approves remaining permissions in OnPermission (< 1 ms)
		}
		if kind == "codex" {
			acpMode = mode // it knows them all (ADR 0052)
		}
		if kind == "opencode" && mode != "plan" {
			acpMode = "build" // its only other mode
		}
		if opts, err := drv.SetConfigOption(ctx, sid, "mode", acpMode); err == nil && len(opts) > 0 {
			last = opts
		}
	}
	return last
}

// effortOption is the id of the option that sets the effort.
func effortOption(kind string) string {
	if kind == "opencode" || kind == "codex" {
		return "effort"
	}
	return "thought_level"
}

// splitAgyModelEffort separates combined model IDs like "gemini-helium-medium"
// into ("gemini-helium", "medium") for ACP's separate model / thought_level options.
func splitAgyModelEffort(kind, model string) (string, string) {
	if kind != "agy" {
		return model, ""
	}
	if eff := FixedEffort(kind, model); eff != "" {
		return strings.TrimSuffix(model, "-"+eff), eff
	}
	return model, ""
}

func acpPoolFor(kind, model string) string {
	if kind == "agy" {
		if model == "" {
			return "agy-gemini"
		}
		return agent.AgyPool(model)
	}
	return kind
}

func (r *Registry) updateACPRunningFromOptions(agentID string, opts []acp.ConfigOption) {
	if len(opts) == 0 {
		return
	}
	var run store.Running
	if prev, ok := r.running.Load(agentID); ok {
		run = prev.(store.Running)
	}
	for _, o := range opts {
		switch o.ID {
		case "model":
			if o.CurrentValue != "" {
				name := o.CurrentValue
				for _, sel := range o.Options {
					if sel.Value == o.CurrentValue && sel.Name != "" {
						name = sel.Name
						break
					}
				}
				run.Model = clip(name, 60)
			}
		case "thought_level", "effort":
			if o.CurrentValue != "" {
				run.Effort = clip(o.CurrentValue, 20)
			}
		case "mode":
			if o.CurrentValue != "" {
				mode := o.CurrentValue
				if mode == "build" {
					mode = "" // OpenCode's usual one
				}
				if cur, ok := r.agentModes.Load(agentID); !ok || cur.(string) != "bypass" {
					r.agentModes.Store(agentID, mode)
				}
			}
		}
	}
	if run.Model != "" || run.Effort != "" {
		r.running.Store(agentID, run)
	}
}

func pickAllowOption(opts []acp.PermissionOption) string {
	// Prefer allow_always first so the ACP server remembers the approval for
	// the session (e.g. MCP tools & shell commands) without extra round-trips.
	for _, o := range opts {
		if o.Kind == "allow_always" {
			return o.OptionID
		}
	}
	for _, o := range opts {
		if o.Kind == "allow_once" {
			return o.OptionID
		}
	}
	for _, o := range opts {
		l := strings.ToLower(o.OptionID + " " + o.Name)
		if strings.Contains(l, "always") && (strings.Contains(l, "allow") || strings.Contains(l, "accept")) {
			return o.OptionID
		}
	}
	for _, o := range opts {
		l := strings.ToLower(o.OptionID + " " + o.Name)
		if strings.Contains(l, "allow") || strings.Contains(l, "accept") {
			return o.OptionID
		}
	}
	if len(opts) > 0 {
		return opts[0].OptionID
	}
	return ""
}

func acpPermissionToPrompt(req acp.RequestPermissionParams) agent.Prompt {
	title := req.ToolCall.Title
	if title == "" {
		title = req.ToolCall.Name
	}
	if title == "" {
		title = "Allow action?"
	}
	var body string
	input := req.ToolCall.RawInput
	if len(input) == 0 {
		input = req.ToolCall.Args
	}
	if cmd, ok := input["CommandLine"].(string); ok && cmd != "" {
		body = cmd
	} else if diff, ok := input["diff"].(string); ok && diff != "" {
		body = clip(diff, 4000)
	} else if len(input) > 0 {
		if b, err := json.MarshalIndent(input, "", "  "); err == nil {
			body = clip(string(b), 1200)
		}
	}
	opts := make([]agent.Option, 0, len(req.Options))
	for _, o := range req.Options {
		label := o.Name
		if label == "" {
			label = o.OptionID
		}
		opts = append(opts, agent.Option{Label: label})
	}
	sum := sha256.Sum256([]byte(req.SessionID + "|" + req.ToolCall.ToolCallID + "|" + title))
	return agent.Prompt{
		ID:      "acp-" + hex.EncodeToString(sum[:6]),
		Title:   title,
		Body:    body,
		Options: opts,
	}
}

// requestAgyUsage has `agy usage --json` read soon, at most once every 60s for
// everyone: ACP agents don't report their account's windows. One asked for too
// early is put off, not dropped, and while a turn goes on it repeats, so caps
// also stop long turns (ADR 0037, ADR 0043).
func (r *Registry) requestAgyUsage() {
	rawCmd, _ := r.commandFor("agy")
	cmdStr := strings.TrimSpace(rawCmd)
	if cmdStr == "" && r.d.FetchAgyUsage == nil {
		return
	}
	r.agyUsageMu.Lock()
	defer r.agyUsageMu.Unlock()
	if r.agyTimer != nil {
		return
	}
	wait := max(0, agyUsageMinRefresh-r.d.Now().Sub(r.lastAgyUsage))
	r.agyTimer = time.AfterFunc(wait, func() {
		r.agyUsageMu.Lock()
		r.agyTimer, r.lastAgyUsage = nil, r.d.Now()
		r.agyUsageMu.Unlock()
		_ = r.readAgyUsage(context.Background(), cmdStr)
		if r.agyTurnOpen() {
			r.requestAgyUsage()
		}
	})
}

func (r *Registry) agyTurnOpen() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.acpSessions {
		s.mu.Lock()
		open := s.kind == "agy" && s.turnActive
		s.mu.Unlock()
		if open {
			return true
		}
	}
	return false
}

// RefreshQuota reads Antigravity's and Codex's windows when the user looks at
// them, at most once a minute: asking sends no message and spends nothing.
// Claude has no such command, so its windows wait for an agent to report them
// (ADR 0046, ADR 0052).
func (r *Registry) RefreshQuota(ctx context.Context) error {
	codex := make(chan struct{})
	go func() {
		defer close(codex)
		if err := r.refreshCodex(ctx); err != nil { // e.g. not signed in: the others still count
			slog.Debug("codex usage refresh", "err", err)
		}
	}()
	err := r.refreshAgy(ctx)
	<-codex
	return err
}

// refreshCodex asks the running Codex, or one started only for that.
func (r *Registry) refreshCodex(ctx context.Context) error {
	rawCmd, ok := r.commandFor("codex")
	binary := stripShellQuotes(rawCmd)
	if !ok || binary == "" || r.d.StartACP != nil || !r.wantACP("codex") {
		return nil
	}
	r.agyUsageMu.Lock()
	if r.d.Now().Sub(r.lastCodexUsage) < agyUsageMinRefresh {
		r.agyUsageMu.Unlock()
		return nil
	}
	r.lastCodexUsage = r.d.Now()
	r.agyUsageMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	read := func(c *acp.CodexAppServerClient) error {
		qs, err := c.Quota(ctx)
		if err != nil || len(qs) == 0 {
			return err
		}
		return r.heardQuota(ctx, qs)
	}
	r.acpDriverMu.Lock()
	running, _ := r.acpDrivers["codex"].(*acp.CodexAppServerClient)
	r.acpDriverMu.Unlock()
	if running != nil && running.Alive() {
		return read(running)
	}
	return acp.CodexOnce(ctx, binary, read)
}

func (r *Registry) refreshAgy(ctx context.Context) error {
	rawCmd, ok := r.commandFor("agy")
	cmdStr := strings.TrimSpace(rawCmd)
	if (!ok || cmdStr == "") && r.d.FetchAgyUsage == nil {
		return nil
	}
	r.agyUsageMu.Lock()
	if r.d.Now().Sub(r.lastAgyUsage) < agyUsageMinRefresh {
		r.agyUsageMu.Unlock()
		return nil
	}
	r.lastAgyUsage = r.d.Now()
	r.agyUsageMu.Unlock()
	return r.readAgyUsage(ctx, cmdStr)
}

func (r *Registry) readAgyUsage(ctx context.Context, cmdStr string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var (
		raw []byte
		err error
	)
	if r.d.FetchAgyUsage != nil {
		raw, err = r.d.FetchAgyUsage(ctx)
	} else {
		raw, err = exec.CommandContext(ctx, stripShellQuotes(cmdStr), "usage", "--json").Output()
	}
	if err != nil {
		slog.Debug("agy usage refresh failed", "err", err)
		return fmt.Errorf("%w: Antigravity didn't say its quota", errs.Conflict)
	}
	quotas := agent.ParseAgyUsageJSON(raw)
	if len(quotas) == 0 {
		return fmt.Errorf("%w: Antigravity didn't say its quota", errs.Conflict)
	}
	return r.heardQuota(ctx, quotas)
}

// heardQuota records what a provider said about the account's windows.
func (r *Registry) heardQuota(ctx context.Context, quotas []agent.Quota) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.accountReading(ctx, quotas, r.d.Now()); err != nil {
		slog.Debug("account windows", "err", err)
		return err
	}
	return nil
}
