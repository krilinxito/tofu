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
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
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
	pending      *pendingACPPerm
	commands     []store.AgentCommand
	ctxUsed      int64
	ctxSize      int64
	turnCancel   context.CancelFunc
	turnActive   bool
	queued       []string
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
		return acp.StartProcess(ctx, binary, []string{"acp"}, "", nil, onExit)
	case "codex":
		if p, err := exec.LookPath("codex-acp"); err == nil && p != "" {
			return acp.StartProcess(ctx, p, nil, "", nil, onExit)
		}
		return acp.StartCodexAppServer(ctx, binary, "", nil, onExit)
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
	if teamKey != "" {
		env = append(env, acp.EnvVar{Name: "TOFU_TEAM_KEY", Value: teamKey})
	}
	return []acp.MCPServer{{
		Name:    "tofu",
		Command: r.d.TofuExe,
		Args:    []string{"mcp"},
		Env:     env,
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
	key := newTeamKey()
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
	applyACPConfig(callCtx, drv, res.SessionID, a.Kind, o.Model, o.Effort, o.Mode)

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
	r.updateACPRunningFromOptions(a.ID, res.ConfigOptions)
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
	key := newTeamKey()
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
	applyACPConfig(callCtx, drv, res.SessionID, a.Kind, a.Model, a.Effort, mode)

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
	r.updateACPRunningFromOptions(a.ID, res.ConfigOptions)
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
	if s.pending != nil {
		select {
		case s.pending.ch <- acp.PermissionOutcome{Outcome: "cancelled"}:
		default:
		}
		s.pending = nil
	}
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

// CloseACP shuts down all open ACP transcript writers and multiplexed drivers
// (called on daemon shutdown or test cleanup; never touches psmux/tmux).
func (r *Registry) CloseACP() {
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
func (r *Registry) inputACP(ctx context.Context, a store.Agent, text string, submit bool) error {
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
	if s.pending != nil {
		s.mu.Unlock()
		return fmt.Errorf("%w: the agent is waiting for an answer", errs.Conflict)
	}
	if s.turnActive {
		s.queued = append(s.queued, text)
		s.mu.Unlock()
		return nil
	}
	acpID := s.acpID
	turnCtx, turnCancel := context.WithCancel(context.Background())
	s.turnActive = true
	s.turnCancel = turnCancel
	s.mu.Unlock()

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
				_ = r.scanAgent(bg, cur, r.d.Now())
				if updated, uerr := r.d.Store.GetAgent(bg, a.ID); uerr == nil {
					cur = updated
					stoppedOrEnded = cur.EndedAt != 0 || cur.Stopped
				}
			}
			r.mu.Unlock()

			var nextText string
			s.mu.Lock()
			if err == nil && !cancelled && !stoppedOrEnded && len(s.queued) > 0 {
				nextText = s.queued[0]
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
			}
			s.mu.Unlock()

			if nextText != "" {
				payload = buildACPPromptBlocks(a.Cwd, nextText, s.driver.Capabilities().AgentCapabilities)
				_ = s.tw.WriteUser(nextText, payload.ImagePaths, payload.FileCount)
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

			if a.Kind == "agy" {
				r.maybeRefreshAgyUsage(a.ID)
			}
			return
		}
	}()
	return nil
}

// cancelACP interrupts the active turn and any open permission dialog on an ACP agent.
func (r *Registry) cancelACP(ctx context.Context, a store.Agent) error {
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	if s == nil {
		return nil
	}
	s.mu.Lock()
	acpID := s.acpID
	s.queued = nil
	if s.pending != nil {
		select {
		case s.pending.ch <- acp.PermissionOutcome{Outcome: "cancelled"}:
		default:
		}
		s.pending = nil
	}
	s.mu.Unlock()
	return s.driver.SessionCancel(ctx, acpID)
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
	if s.pending == nil {
		return agent.Prompt{}, false
	}
	return s.pending.prompt, true
}

// answerACP resolves an open ACP permission dialog without screen scraping.
func (r *Registry) answerACP(ctx context.Context, a store.Agent, ans Answer) (*agent.Prompt, error) {
	r.mu.Lock()
	s := r.acpSessions[a.ID]
	r.mu.Unlock()
	if s == nil {
		return nil, errDialogChanged
	}
	s.mu.Lock()
	p := s.pending
	if p == nil || p.prompt.ID != ans.ID {
		s.mu.Unlock()
		return nil, errDialogChanged
	}
	var outcome acp.PermissionOutcome
	if ans.Cancel {
		outcome = acp.PermissionOutcome{Outcome: "cancelled"}
	} else {
		if ans.Option < 0 || ans.Option >= len(p.req.Options) {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: no such option", errs.BadRequest)
		}
		outcome = acp.PermissionOutcome{
			Outcome:  "selected",
			OptionID: p.req.Options[ans.Option].OptionID,
		}
	}
	s.pending = nil
	ch := p.ch
	s.mu.Unlock()

	select {
	case ch <- outcome:
	default:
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
	opts := applyACPConfig(callCtx, drv, acpID, a.Kind, nextModel, nextEffort, nextMode)

	a.Model = nextModel
	a.Effort = specEffort(a.Kind, nextModel, nextEffort)
	a.Mode = nextMode
	if nextMode != "" {
		r.agentModes.Store(a.ID, nextMode)
	} else if mode != nil {
		r.agentModes.Delete(a.ID)
	}
	// If switched into Turbo/bypass while a permission prompt is already open,
	// immediately auto-approve it so the agent resumes without waiting.
	if nextMode == "bypass" {
		s.mu.Lock()
		if s.pending != nil {
			if id := pickAllowOption(s.pending.req.Options); id != "" {
				select {
				case s.pending.ch <- acp.PermissionOutcome{Outcome: "selected", OptionID: id}:
				default:
				}
				s.pending = nil
			}
		}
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
		label := u.Title
		if label == "" {
			label = u.Name
		}
		if label != "" {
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

	prompt := acpPermissionToPrompt(req)
	ch := make(chan acp.PermissionOutcome, 1)
	s.mu.Lock()
	s.pending = &pendingACPPerm{prompt: prompt, req: req, ch: ch}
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
	if s.pending != nil && s.pending.ch == ch {
		s.pending = nil
	}
	s.mu.Unlock()

	s.reg.mu.Lock()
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
		if s.reg.acpSessions[s.agentID] != s {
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
		if opts, err := drv.SetConfigOption(ctx, sid, "thought_level", effort); err == nil && len(opts) > 0 {
			last = opts
		}
	}
	if mode != "" {
		acpMode := mode
		if mode == "bypass" {
			acpMode = "auto" // Tofu auto-approves remaining permissions in OnPermission (< 1 ms)
		}
		if opts, err := drv.SetConfigOption(ctx, sid, "mode", acpMode); err == nil && len(opts) > 0 {
			last = opts
		}
	}
	return last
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
		case "thought_level":
			if o.CurrentValue != "" {
				run.Effort = clip(o.CurrentValue, 20)
			}
		case "mode":
			if o.CurrentValue != "" {
				if cur, ok := r.agentModes.Load(agentID); !ok || cur.(string) != "bypass" {
					r.agentModes.Store(agentID, o.CurrentValue)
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

// maybeRefreshAgyUsage runs `agy usage --json` in the background (throttled
// globally to at most once every 60s) so 5h/weekly quota bars, Sleep Safe, and
// Agent Relay stay accurate for ACP agy sessions (ADR 0037).
func (r *Registry) maybeRefreshAgyUsage(agentID string) {
	now := r.d.Now()
	r.agyUsageMu.Lock()
	if now.Sub(r.lastAgyUsage) < agyUsageMinRefresh {
		r.agyUsageMu.Unlock()
		return
	}
	r.lastAgyUsage = now
	r.agyUsageMu.Unlock()

	rawCmd, _ := r.commandFor("agy")
	cmdStr := strings.TrimSpace(rawCmd)
	if cmdStr == "" && r.d.FetchAgyUsage == nil {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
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
			return
		}
		quotas := agent.ParseAgyUsageJSON(raw)
		if len(quotas) == 0 {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if a, err := r.d.Store.GetAgent(ctx, agentID); err == nil {
			if err := r.measure(ctx, a, quotas); err != nil {
				slog.Debug("acp agy usage measure", "err", err)
			}
		}
	}()
}
