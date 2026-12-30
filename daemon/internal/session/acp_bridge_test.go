package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/acp"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// mockACPDriver implements acp.Driver in memory for testing Registry's hybrid ACP bridge.
type mockACPDriver struct {
	mu          sync.Mutex
	alive       bool
	done        chan struct{}
	nextSess    int
	sinks       map[string]acp.SessionSink
	configs     map[string]map[string]string
	lastNew     acp.SessionNewParams
	lastPrompt  acp.SessionPromptParams
	prompts     []string
	promptHook  func(ctx context.Context, p acp.SessionPromptParams) (acp.SessionPromptResult, error, bool)
	needPerm    bool
	permOutcome chan acp.PermissionOutcome
	closedIDs   []string
	cancels     []string
}

func newMockACPDriver() *mockACPDriver {
	return &mockACPDriver{
		alive:       true,
		done:        make(chan struct{}),
		sinks:       map[string]acp.SessionSink{},
		configs:     map[string]map[string]string{},
		permOutcome: make(chan acp.PermissionOutcome, 10),
	}
}

func (m *mockACPDriver) Initialize(ctx context.Context) (acp.InitializeResult, error) {
	return acp.InitializeResult{
		ProtocolVersion: 1,
		AgentInfo:       acp.AgentInfo{Name: "Mock ACP", Version: "1.0"},
		AgentCapabilities: acp.AgentCapabilities{
			LoadSession:        true,
			PromptCapabilities: json.RawMessage(`{"image":true,"audio":true,"embeddedContext":true}`),
			Meta: map[string]any{
				"antigravity": map[string]any{
					"systemPrompt": map[string]any{"append": true},
					"turnUsage":    true,
				},
			},
		},
	}, nil
}

func (m *mockACPDriver) SessionNew(ctx context.Context, p acp.SessionNewParams) (acp.SessionNewResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextSess++
	m.lastNew = p
	sid := "acp-sess-" + string(rune('0'+m.nextSess))
	m.configs[sid] = map[string]string{"model": "gemini-4-neon", "thought_level": "high", "mode": "default"}
	return acp.SessionNewResult{
		SessionID: sid,
		ConfigOptions: []acp.ConfigOption{
			{ID: "model", CurrentValue: "gemini-4-neon", Options: []acp.ConfigOptionSelectValue{{Value: "gemini-4-neon", Name: "Gemini Neon"}, {Value: "gemini-helium", Name: "Gemini Helium"}}},
			{ID: "thought_level", CurrentValue: "high"},
			{ID: "mode", CurrentValue: "default"},
		},
	}, nil
}

func (m *mockACPDriver) SessionResume(ctx context.Context, p acp.SessionResumeParams) (acp.SessionNewResult, error) {
	return acp.SessionNewResult{SessionID: p.SessionID}, nil
}

func (m *mockACPDriver) SessionClose(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	m.closedIDs = append(m.closedIDs, sessionID)
	m.mu.Unlock()
	return nil
}

func (m *mockACPDriver) SessionPrompt(ctx context.Context, p acp.SessionPromptParams) (acp.SessionPromptResult, error) {
	m.mu.Lock()
	m.lastPrompt = p
	if len(p.Prompt) > 0 {
		m.prompts = append(m.prompts, p.Prompt[0].Text)
	}
	sink := m.sinks[p.SessionID]
	needPerm := m.needPerm
	hook := m.promptHook
	m.mu.Unlock()

	if hook != nil {
		if res, err, handled := hook(ctx, p); handled {
			return res, err
		}
	}

	if sink != nil && needPerm {
		out := sink.OnPermission(ctx, acp.RequestPermissionParams{
			SessionID: p.SessionID,
			ToolCall:  acp.SessionUpdate{ToolCallID: "tc-1", Name: "run_command", Title: "go test ./...", RawInput: map[string]any{"CommandLine": "go test ./..."}},
			Options: []acp.PermissionOption{
				{OptionID: "allow", Name: "Allow", Kind: "allow_once"},
				{OptionID: "deny", Name: "Deny", Kind: "reject_once"},
			},
		})
		m.permOutcome <- out
	}
	if sink != nil {
		sink.OnUpdate(acp.SessionUpdate{
			SessionUpdate: "usage_update",
			Used:          2400,
			Size:          1048576,
		})
		sink.OnUpdate(acp.SessionUpdate{
			SessionUpdate: "available_commands_update",
			AvailableCommands: []acp.AvailableCommand{
				{Name: "tofu", Description: "Tofu workspace"},
			},
		})
		sink.OnUpdate(acp.SessionUpdate{
			SessionUpdate: "agent_message_chunk",
			MessageID:     "m1",
			Content:       []byte(`{"type":"text","text":"Done cleanly."}`),
		})
	}
	return acp.SessionPromptResult{
		StopReason: "end_turn",
		Usage:      &acp.TurnUsage{InputTokens: 1500, OutputTokens: 300, CachedReadTokens: 600},
	}, nil
}

func (m *mockACPDriver) SessionCancel(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	m.cancels = append(m.cancels, sessionID)
	m.mu.Unlock()
	return nil
}

func (m *mockACPDriver) SetConfigOption(ctx context.Context, sessionID, configID, value string) ([]acp.ConfigOption, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.configs[sessionID] == nil {
		m.configs[sessionID] = map[string]string{}
	}
	m.configs[sessionID][configID] = value
	return []acp.ConfigOption{
		{ID: "model", CurrentValue: m.configs[sessionID]["model"]},
		{ID: "thought_level", CurrentValue: m.configs[sessionID]["thought_level"]},
		{ID: "mode", CurrentValue: m.configs[sessionID]["mode"]},
	}, nil
}

func (m *mockACPDriver) BindSession(sessionID string, sink acp.SessionSink) {
	m.mu.Lock()
	m.sinks[sessionID] = sink
	m.mu.Unlock()
}

func (m *mockACPDriver) UnbindSession(sessionID string) {
	m.mu.Lock()
	delete(m.sinks, sessionID)
	m.mu.Unlock()
}

func (m *mockACPDriver) Capabilities() acp.InitializeResult {
	r, _ := m.Initialize(context.Background())
	return r
}

func (m *mockACPDriver) Alive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alive
}

func (m *mockACPDriver) Done() <-chan struct{} { return m.done }

func (m *mockACPDriver) Close() error {
	m.mu.Lock()
	if m.alive {
		m.alive = false
		close(m.done)
	}
	m.mu.Unlock()
	return nil
}

func TestHybridACPMultiplexTurboInteractiveAndFallback(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "p1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}

	drv := newMockACPDriver()
	drv.needPerm = true
	var usageCalls atomic.Int32
	fakeMux := mux.NewFake()

	reg := New(Deps{
		Store:       st,
		Mux:         fakeMux,
		Device:      "pc",
		APIURL:      "http://127.0.0.1:47800",
		DataDir:     dir,
		TofuExe:     "tofu.exe",
		Transcripts: transcript.Dirs{filepath.Join(dir, "acp-transcripts")},
		Commands:    map[string]string{"claude": "claude", "agy": "agy", "opencode": "opencode", "codex": "codex"},
		Runtime: func() settings.RuntimeSettings {
			return settings.RuntimeSettings{Agy: settings.RuntimeACP, OpenCode: settings.RuntimeACP, Codex: settings.RuntimeACP}
		},
		StartACP: func(ctx context.Context, kind string) (acp.Driver, error) {
			if kind == "agy" {
				return drv, nil
			}
			// Simulate opencode/codex binary not supporting ACP -> must transparently fall back to PTY!
			return nil, errors.New("not supported")
		},
		FetchAgyUsage: func(ctx context.Context) ([]byte, error) {
			usageCalls.Add(1)
			return []byte(`{"command":{"name":"usage","data":{"groups":[{"name":"Gemini","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.8}]}]}}}`), nil
		},
	})
	defer reg.CloseACP()

	// 1. Claude ALWAYS stays on PTY (psmux), never ACP.
	vClaude, err := reg.Create(ctx, CreateOpts{Project: "p1", Title: "claude-pty", Agent: "claude"})
	if err != nil {
		t.Fatalf("create claude: %v", err)
	}
	if vClaude.Agents[0].Runtime != settings.RuntimePTY {
		t.Fatalf("claude must use pty runtime, got %q", vClaude.Agents[0].Runtime)
	}

	// 2. OpenCode falls back transparently to PTY when ACP init fails.
	vOC, err := reg.Create(ctx, CreateOpts{Project: "p1", Title: "oc-fallback", Agent: "opencode"})
	if err != nil {
		t.Fatalf("create opencode fallback: %v", err)
	}
	if vOC.Agents[0].Runtime != settings.RuntimePTY {
		t.Fatalf("opencode fallback should use pty, got %q", vOC.Agents[0].Runtime)
	}

	// 3. Antigravity (agy) Turbo (bypass) auto-approves permissions in < 1ms on shared ACP driver.
	vTurbo, err := reg.Create(ctx, CreateOpts{Project: "p1", Title: "agy-turbo", Agent: "agy", Model: "gemini-helium-medium", Mode: "bypass"})
	if err != nil {
		t.Fatalf("create agy turbo: %v", err)
	}
	agTurbo := vTurbo.Agents[0]
	if agTurbo.Runtime != settings.RuntimeACP || agTurbo.State != StateIdle {
		t.Fatalf("expected acp idle agent, got runtime=%q state=%q", agTurbo.Runtime, agTurbo.State)
	}
	if err := reg.Input(ctx, vTurbo.ID, agTurbo.ID, "hello turbo", true); err != nil {
		t.Fatalf("input turbo: %v", err)
	}
	select {
	case out := <-drv.permOutcome:
		if out.Outcome != "selected" || out.OptionID != "allow" {
			t.Fatalf("expected turbo auto-allow, got %+v", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turbo permission outcome")
	}

	// Wait for turn completion and verify throttled agy usage refresh ran once.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := reg.AgentView(ctx, vTurbo.ID, agTurbo.ID)
		if cur.State == StateIdle && cur.Context != nil && cur.Context.Used == 2400 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cur, err := reg.AgentView(ctx, vTurbo.ID, agTurbo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Context == nil || cur.Context.Used != 2400 {
		t.Fatalf("expected live ACP context used=2400, got %+v", cur.Context)
	}
	if len(cur.AvailableCommands) != 1 || cur.AvailableCommands[0].Name != "tofu" {
		t.Fatalf("expected available_commands_update populated, got %+v", cur.AvailableCommands)
	}

	// 4. Second agy agent in SAME process with interactive mode ("default") prompts the user!
	agInter, err := reg.AddAgent(ctx, vTurbo.ID, AddOpts{Kind: "agy", Mode: "default"})
	if err != nil {
		t.Fatalf("add interactive agy: %v", err)
	}
	if err := reg.Input(ctx, vTurbo.ID, agInter.ID, "hello interactive", true); err != nil {
		t.Fatalf("input interactive: %v", err)
	}
	// Wait for pending permission prompt to surface via reg.Prompt()
	var promptID string
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		p, err := reg.Prompt(ctx, vTurbo.ID, agInter.ID)
		if err == nil && p != nil {
			promptID = p.ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if promptID == "" {
		t.Fatal("expected interactive ACP agent to surface a permission prompt")
	}
	if _, err := reg.Answer(ctx, vTurbo.ID, agInter.ID, Answer{ID: promptID, Option: 1}); err != nil {
		t.Fatalf("answer deny: %v", err)
	}
	select {
	case out := <-drv.permOutcome:
		if out.Outcome != "selected" || out.OptionID != "deny" {
			t.Fatalf("expected user deny, got %+v", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for interactive permission outcome")
	}

	// 5. Hot model/effort/mode switching via SetBudget (PATCH /agents/{a}).
	newModel, newEffort, newMode := "gemini-4-neon", "xhigh", "accept-edits"
	patched, err := reg.SetBudget(ctx, vTurbo.ID, agInter.ID, BudgetPatch{
		Model: &newModel, Effort: &newEffort, Mode: &newMode,
	})
	if err != nil {
		t.Fatalf("hot patch acp config: %v", err)
	}
	if patched.Model != "gemini-4-neon" || patched.Effort != "xhigh" || patched.Mode != "accept-edits" {
		t.Fatalf("unexpected patched agent: model=%q effort=%q mode=%q", patched.Model, patched.Effort, patched.Mode)
	}

	// 6. Toggle Co-Pilot -> Factory upgrades live ACP agents to Turbo (bypass), and back restores accept-edits!
	if _, err := reg.SetFactory(ctx, vTurbo.ID, &store.FactoryConfig{Enabled: true}); err != nil {
		t.Fatalf("enable factory: %v", err)
	}
	afterFac, _ := reg.AgentView(ctx, vTurbo.ID, agInter.ID)
	if afterFac.Mode != "bypass" {
		t.Fatalf("expected Factory to switch ACP agent to bypass, got %q", afterFac.Mode)
	}
	if _, err := reg.SetFactory(ctx, vTurbo.ID, &store.FactoryConfig{Enabled: false}); err != nil {
		t.Fatalf("disable factory: %v", err)
	}
	afterCopilot, _ := reg.AgentView(ctx, vTurbo.ID, agInter.ID)
	if afterCopilot.Mode != "accept-edits" {
		t.Fatalf("expected Co-Pilot to restore accept-edits, got %q", afterCopilot.Mode)
	}

	// 7. Throttling: 2 turns within 60s should invoke agy usage refresh at most once.
	time.Sleep(80 * time.Millisecond)
	if c := usageCalls.Load(); c != 1 {
		t.Fatalf("expected agy usage refresh throttled to 1 call, got %d", c)
	}
}

func TestACPBridgeNativeAttachmentsAndThumbnail(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "p1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}
	attDir := filepath.Join(dir, ".tofu", "attachments")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "shot-11111111.png"), acpTinyPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "spec-22222222.md"), []byte("# Spec\nHi"), 0o600); err != nil {
		t.Fatal(err)
	}

	drv := newMockACPDriver()
	reg := New(Deps{
		Store:       st,
		Mux:         mux.NewFake(),
		Device:      "pc",
		APIURL:      "http://127.0.0.1:47800",
		DataDir:     dir,
		TofuExe:     "tofu.exe",
		Transcripts: transcript.Dirs{filepath.Join(dir, "acp-transcripts")},
		Commands:    map[string]string{"agy": "agy"},
		Runtime: func() settings.RuntimeSettings {
			return settings.RuntimeSettings{Agy: settings.RuntimeACP}
		},
		StartACP: func(ctx context.Context, kind string) (acp.Driver, error) {
			return drv, nil
		},
	})
	defer reg.CloseACP()

	v, err := reg.Create(ctx, CreateOpts{Project: "p1", Title: "acp-att", Agent: "agy", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	ag := v.Agents[0]

	msg := "@.tofu/attachments/shot-11111111.png @.tofu/attachments/spec-22222222.md\nReview this"
	if err := reg.Input(ctx, v.ID, ag.ID, msg, true); err != nil {
		t.Fatalf("input: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drv.mu.Lock()
		n := len(drv.lastPrompt.Prompt)
		drv.mu.Unlock()
		if n == 3 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	drv.mu.Lock()
	blocks := append([]acp.ContentBlock(nil), drv.lastPrompt.Prompt...)
	drv.mu.Unlock()
	if len(blocks) != 3 || blocks[0].Type != "text" || blocks[1].Type != "image" || blocks[2].Type != "resource" {
		t.Fatalf("expected [text, image, resource], got %+v", blocks)
	}

	page, err := reg.Transcript(ctx, v.ID, ag.ID, TranscriptQuery{Before: -1, After: -1})
	if err != nil {
		t.Fatalf("transcript: %v", err)
	}
	if len(page.Items) == 0 || page.Items[0].Images != 1 || page.Items[0].Files != 1 {
		t.Fatalf("expected user item with 1 image and 1 file, got %+v", page.Items)
	}
	mime, data, err := reg.Image(ctx, v.ID, ag.ID, "", page.Conversation, page.Items[0].ID, 0)
	if err != nil || mime != "image/png" || !bytes.Equal(data, acpTinyPNG) {
		t.Fatalf("reg.Image failed: mime=%q len=%d err=%v", mime, len(data), err)
	}
}

func TestTurboPersistenceAutoUnblockAndLiveOrchestraEdit(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "p1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}

	drv := newMockACPDriver()
	drv.needPerm = true
	fakeMux := mux.NewFake()
	reg := New(Deps{
		Store:         st,
		Mux:           fakeMux,
		Device:        "pc",
		APIURL:        "http://127.0.0.1:47800",
		DataDir:       dir,
		TofuExe:       "tofu.exe",
		Transcripts:   transcript.Dirs{filepath.Join(dir, "acp-transcripts")},
		Commands:      map[string]string{"claude": "claude", "agy": "agy"},
		TeamAutoStart: func() bool { return true },
		Runtime: func() settings.RuntimeSettings {
			return settings.RuntimeSettings{Agy: settings.RuntimeACP}
		},
		StartACP: func(ctx context.Context, kind string) (acp.Driver, error) {
			return drv, nil
		},
	})
	defer reg.CloseACP()

	// 1. pickAllowOption must prefer allow_always over allow_once.
	gotOpt := pickAllowOption([]acp.PermissionOption{
		{OptionID: "once", Name: "Allow once", Kind: "allow_once"},
		{OptionID: "always", Name: "Allow always", Kind: "allow_always"},
	})
	if gotOpt != "always" {
		t.Fatalf("expected allow_always preferred, got %q", gotOpt)
	}

	// 2. Start a Turbo ACP agent, wipe in-memory agentModes (simulate restart),
	//    and confirm persisted SQLite mode still auto-approves OnPermission.
	v, err := reg.Create(ctx, CreateOpts{Project: "p1", Title: "turbo-live", Agent: "agy", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	orch := v.Agents[0]
	stored, err := st.GetAgent(ctx, orch.ID)
	if err != nil || stored.Mode != "bypass" {
		t.Fatalf("expected mode=bypass persisted in SQLite, got %q err=%v", stored.Mode, err)
	}
	reg.agentModes.Delete(orch.ID) // simulate cold in-memory map
	if err := reg.Input(ctx, v.ID, orch.ID, "run Get-ChildItem", true); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-drv.permOutcome:
		if out.Outcome != "selected" || out.OptionID != "allow" {
			t.Fatalf("expected persisted bypass auto-approval, got %+v", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for persisted bypass auto-approval")
	}

	// 3. ComposeTeam from a Turbo orchestrator inherits bypass + ClaudeAuto!
	rawKey := "secret-key-compose"
	stored.TeamKey = hashKey(rawKey)
	if err := st.UpdateAgent(ctx, stored); err != nil {
		t.Fatal(err)
	}
	compRes, err := reg.ComposeTeam(ctx, orch.ID, rawKey, ComposeTeamOpts{
		Reason: "Add coder and reviewer",
		Roles: []ComposeRole{
			{Role: "coder", Kind: "agy", Model: "gemini-helium-medium"},
			{Role: "reviewer", Kind: "claude", Model: "sonnet"},
		},
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("ComposeTeam: %v", err)
	}
	if !compRes.Team.ClaudeAuto {
		t.Fatal("expected Turbo orchestrator ComposeTeam to enable ClaudeAuto")
	}
	coderM, _ := compRes.Team.Member("coder")
	revM, _ := compRes.Team.Member("reviewer")
	if coderM.Mode != "bypass" || revM.Mode != "bypass" {
		t.Fatalf("expected composed roles to inherit bypass, got coder=%q reviewer=%q", coderM.Mode, revM.Mode)
	}

	// 4. SpawnTeamRole starts a live worker directly for coder & reviewer.
	wCoder, err := reg.SpawnTeamRole(ctx, v.ID, "coder")
	if err != nil || wCoder.Role != "coder" || wCoder.Mode != "bypass" {
		t.Fatalf("SpawnTeamRole coder: %+v err=%v", wCoder, err)
	}
	wRev, err := reg.SpawnTeamRole(ctx, v.ID, "reviewer")
	if err != nil || wRev.Role != "reviewer" {
		t.Fatalf("SpawnTeamRole reviewer: %+v err=%v", wRev, err)
	}

	// 5. UpdateTeam hot-switches live ACP coder model/mode, relays PTY reviewer when applyLive=true,
	//    and stops workers whose role was removed.
	updatedTeam := compRes.Team
	updatedTeam.Members = []store.Member{
		updatedTeam.Members[0],
		{Role: "coder", Kind: "agy", Model: "gemini-4-neon", Effort: "xhigh", Mode: "accept-edits"},
	}
	vAfter, err := reg.UpdateTeam(ctx, v.ID, updatedTeam, nil, true)
	if err != nil {
		t.Fatalf("UpdateTeam: %v", err)
	}
	gotCoder, _ := reg.AgentView(ctx, v.ID, wCoder.ID)
	if gotCoder.Model != "gemini-4-neon" || gotCoder.Effort != "xhigh" || gotCoder.Mode != "accept-edits" {
		t.Fatalf("expected live ACP coder hot-updated, got model=%q effort=%q mode=%q", gotCoder.Model, gotCoder.Effort, gotCoder.Mode)
	}
	gotRev, _ := st.GetAgent(ctx, wRev.ID)
	if gotRev.EndedAt == 0 {
		t.Fatalf("expected removed reviewer role worker to be stopped, got ended_at=0 in %+v", vAfter.Agents)
	}

	// 6. Flipping a blocked interactive ACP worker to bypass immediately unblocks its pending permission!
	if err := reg.Input(ctx, v.ID, wCoder.ID, "needs permission", true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if p, _ := reg.Prompt(ctx, v.ID, wCoder.ID); p != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	updatedTeam.Members[1].Mode = "bypass"
	if _, err := reg.UpdateTeam(ctx, v.ID, updatedTeam, nil, false); err != nil {
		t.Fatalf("UpdateTeam back to bypass: %v", err)
	}
	select {
	case out := <-drv.permOutcome:
		if out.Outcome != "selected" || out.OptionID != "allow" {
			t.Fatalf("expected pending permission auto-approved on live Turbo switch, got %+v", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-unblock when switching live ACP agent to bypass")
	}
}

func TestACPQueueFollowUpsAndCancel(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Name: "p1", Root: dir, Source: "local"}); err != nil {
		t.Fatal(err)
	}

	drv := newMockACPDriver()
	startedCh := make(chan string, 10)
	releaseCh := make(chan string, 10) // "" = normal end_turn, "cancelled" = cancelled stop reason
	drv.promptHook = func(ctx context.Context, p acp.SessionPromptParams) (acp.SessionPromptResult, error, bool) {
		txt := ""
		if len(p.Prompt) > 0 {
			txt = p.Prompt[0].Text
		}
		startedCh <- txt
		stopReason := <-releaseCh
		if stopReason == "" {
			stopReason = "end_turn"
		}
		return acp.SessionPromptResult{StopReason: stopReason}, nil, true
	}

	reg := New(Deps{
		Store:       st,
		Mux:         mux.NewFake(),
		Device:      "pc",
		APIURL:      "http://127.0.0.1:47800",
		DataDir:     dir,
		TofuExe:     "tofu.exe",
		Transcripts: transcript.Dirs{filepath.Join(dir, "acp-transcripts")},
		Commands:    map[string]string{"agy": "agy"},
		Runtime: func() settings.RuntimeSettings {
			return settings.RuntimeSettings{Agy: settings.RuntimeACP}
		},
		StartACP: func(ctx context.Context, kind string) (acp.Driver, error) {
			return drv, nil
		},
	})
	defer reg.CloseACP()

	v, err := reg.Create(ctx, CreateOpts{Project: "p1", Title: "acp-queue", Agent: "agy", Mode: "bypass"})
	if err != nil {
		t.Fatal(err)
	}
	ag := v.Agents[0]

	// 1. Send prompt 1, then prompt 2 & 3 while prompt 1 is still active — zero 409 error!
	if err := reg.Input(ctx, v.ID, ag.ID, "first turn", true); err != nil {
		t.Fatalf("input 1: %v", err)
	}
	if got := <-startedCh; got != "first turn" {
		t.Fatalf("expected first turn started, got %q", got)
	}
	if err := reg.Input(ctx, v.ID, ag.ID, "second turn", true); err != nil {
		t.Fatalf("input 2 mid-turn must enqueue without 409: %v", err)
	}
	if err := reg.Input(ctx, v.ID, ag.ID, "third turn", true); err != nil {
		t.Fatalf("input 3 mid-turn must enqueue without 409: %v", err)
	}

	// Release turn 1 -> turn 2 starts seamlessly -> release turn 2 -> turn 3 starts seamlessly.
	releaseCh <- "end_turn"
	select {
	case got := <-startedCh:
		if got != "second turn" {
			t.Fatalf("expected second turn next, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for queued second turn")
	}
	releaseCh <- "end_turn"
	select {
	case got := <-startedCh:
		if got != "third turn" {
			t.Fatalf("expected third turn next, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for queued third turn")
	}
	releaseCh <- "end_turn"

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := reg.AgentView(ctx, v.ID, ag.ID)
		if cur.State == StateIdle {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if cur, _ := reg.AgentView(ctx, v.ID, ag.ID); cur.State != StateIdle {
		t.Fatalf("expected idle after queue drained, got %s", cur.State)
	}

	// 2. Cancel clears pending queued follow-ups so cancelled work does not keep firing.
	if err := reg.Input(ctx, v.ID, ag.ID, "turn four", true); err != nil {
		t.Fatalf("input 4: %v", err)
	}
	if got := <-startedCh; got != "turn four" {
		t.Fatalf("expected turn four started, got %q", got)
	}
	if err := reg.Input(ctx, v.ID, ag.ID, "must not run", true); err != nil {
		t.Fatalf("input 5 queued: %v", err)
	}
	if err := reg.Keys(ctx, v.ID, ag.ID, []string{"Escape"}); err != nil {
		t.Fatalf("cancel via Escape: %v", err)
	}
	releaseCh <- "cancelled"

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := reg.AgentView(ctx, v.ID, ag.ID)
		if cur.State == StateIdle {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	select {
	case got := <-startedCh:
		t.Fatalf("queued prompt should have been cleared on cancel, but started %q", got)
	case <-time.After(80 * time.Millisecond):
	}
}
