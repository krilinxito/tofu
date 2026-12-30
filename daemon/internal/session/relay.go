package session

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/gitenv"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// relayChain tracks visited (kind, model) pairs and hop count across a chain of
// automatic replacements so Tofu never cycles or loops infinitely (ADR 0035).
type relayChain struct {
	hops    int
	visited map[string]bool
}

// RelayOpts optionally overrides which replacement agent to launch when the
// user triggers a manual 1-click relay. Empty Kind resolves automatically from
// the role's fallback override or the device's global Fallback rules.
type RelayOpts struct {
	Kind   string `json:"kind,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// RelayResult is returned by RelayAgent (POST /sessions/{s}/agents/{a}/relay).
type RelayResult struct {
	Agent    store.Agent `json:"agent"`
	Replaced string      `json:"replaced"`
	Reason   string      `json:"reason"`
}

func relaySig(kind, model string) string {
	return strings.ToLower(strings.TrimSpace(kind)) + "|" + strings.ToLower(strings.TrimSpace(model))
}

func (r *Registry) effectiveModel(a store.Agent) string {
	if a.Model != "" {
		return a.Model
	}
	if x, ok := r.running.Load(a.ID); ok {
		if m := x.(store.Running).Model; m != "" {
			return m
		}
	}
	return ""
}

func (r *Registry) fallbackConfig() settings.Fallback {
	if r.d.Fallback == nil {
		return settings.Fallback{Mode: settings.FallbackModeOff}
	}
	return r.d.Fallback()
}

// RelayAgent replaces an existing agent (capped, errored, ended, or idle) with
// a configured or explicitly chosen backup provider/model in the same session,
// preserving worktree, role, open orchestra handoff, and compact disk/transcript context.
func (r *Registry) RelayAgent(ctx context.Context, sessionRef, agentRef string, o RelayOpts) (RelayResult, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()

	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return RelayResult{}, err
	}
	if a.Kind == "shell" {
		return RelayResult{}, fmt.Errorf("%w: shell panes cannot be relayed", errs.BadRequest)
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return RelayResult{}, err
	}

	var cand settings.FallbackTarget
	if strings.TrimSpace(o.Kind) != "" {
		cand = settings.FallbackTarget{
			Kind:   strings.ToLower(strings.TrimSpace(o.Kind)),
			Model:  strings.TrimSpace(o.Model),
			Effort: strings.TrimSpace(o.Effort),
			Mode:   strings.TrimSpace(o.Mode),
		}
		if err := r.checkKind(cand.Kind); err != nil {
			return RelayResult{}, err
		}
		if err := checkSpec(cand.Kind, cand.Model, cand.Effort, cand.Mode); err != nil {
			return RelayResult{}, err
		}
	} else {
		cfg := r.fallbackConfig()
		picked, ok := r.pickRelayCandidateLocked(ctx, x, a, cfg, false)
		if !ok {
			return RelayResult{}, fmt.Errorf("%w: no available fallback with free 5h quota configured for %s", errs.Conflict, formatAgentLabel(a.Kind, r.effectiveModel(a)))
		}
		cand = picked
	}

	reason := strings.TrimSpace(o.Reason)
	if reason == "" {
		switch {
		case a.Stopped || a.State == StateOverLimit:
			reason = "limit reached"
		case a.State == StateError:
			reason = "agent stopped with an error"
		case a.EndedAt != 0:
			reason = "agent ended"
		default:
			reason = "manual relay"
		}
	}

	next, err := r.executeRelayLocked(ctx, x, a, cand, reason, false)
	if err != nil {
		return RelayResult{}, err
	}
	next, err = r.fill(ctx, next)
	if err != nil {
		return RelayResult{}, err
	}
	return RelayResult{Agent: next, Replaced: a.ID, Reason: reason}, nil
}

// maybeAutoRelayLocked checks whether the user configured an automatic fallback
// chain for agent a on trigger ("quota" | "error") and, if an installed backup
// provider/model has free 5h quota, launches it seamlessly. Called with r.mu held.
func (r *Registry) maybeAutoRelayLocked(ctx context.Context, a store.Agent, trigger, reason string) bool {
	if a.Kind == "shell" || r.relayedFrom[a.ID] {
		return false
	}
	cfg := r.fallbackConfig()
	if cfg.Mode == "" || cfg.Mode == settings.FallbackModeOff {
		return false
	}
	if trigger == "quota" && !cfg.OnQuota {
		return false
	}
	if trigger == "error" && !cfg.OnError {
		return false
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return false
	}
	isFactory := x.Factory != nil && x.Factory.Enabled
	if cfg.Mode == settings.FallbackModeFactory && !isFactory {
		return false
	}
	if x.Team != nil && x.Team.Paused {
		return false
	}
	maxHops := cfg.MaxHops
	if maxHops <= 0 {
		maxHops = 2
	}
	if chain := r.relayLineage[a.ID]; chain != nil && chain.hops >= maxHops {
		slog.Info("auto-relay skipped: max hops reached", "agent", a.ID, "hops", chain.hops)
		return false
	}

	cand, ok := r.pickRelayCandidateLocked(ctx, x, a, cfg, true)
	if !ok {
		return false
	}
	next, err := r.executeRelayLocked(ctx, x, a, cand, reason, true)
	if err != nil {
		slog.Warn("auto-relay failed", "agent", a.ID, "target", cand.Kind, "model", cand.Model, "err", err)
		return false
	}
	slog.Info("agent auto-relayed", "session", x.ID, "from", a.ID, "to", next.ID, "target", cand.Kind, "model", cand.Model, "reason", reason)
	return true
}

func (r *Registry) hasOpenHandoffLocked(agentID string) bool {
	for _, h := range r.handoffs {
		if h.To == agentID && h.open() {
			return true
		}
	}
	return false
}

// pickRelayCandidateLocked finds the first installed candidate in the role's
// override chain or matching global fallback rule that hasn't been visited in
// this lineage and still has free 5h quota. Called with r.mu held.
func (r *Registry) pickRelayCandidateLocked(ctx context.Context, x store.Session, a store.Agent, cfg settings.Fallback, checkLineage bool) (settings.FallbackTarget, bool) {
	candidates := r.matchingChainLocked(x, a, cfg)
	if len(candidates) == 0 {
		return settings.FallbackTarget{}, false
	}

	effModel := r.effectiveModel(a)
	selfSig := relaySig(a.Kind, effModel)
	var visited map[string]bool
	if checkLineage {
		if ch := r.relayLineage[a.ID]; ch != nil {
			visited = ch.visited
		}
	}

	qs, _ := r.d.Store.LatestQuota(ctx)
	now := r.d.Now().Unix()
	poolUsed := map[string]float64{}
	for _, q := range qs {
		if q.Window != agent.Window5h {
			continue
		}
		if q.Resets > 0 && q.Resets <= now {
			continue // window already expired
		}
		poolUsed[q.Pool] = q.Used
	}

	for _, cand := range candidates {
		if cand.Kind == "" || cand.Kind == "shell" {
			continue
		}
		if _, installed := r.commandFor(cand.Kind); !installed {
			continue
		}
		if err := checkSpec(cand.Kind, cand.Model, cand.Effort, cand.Mode); err != nil {
			continue
		}
		sig := relaySig(cand.Kind, cand.Model)
		if sig == selfSig {
			continue
		}
		if visited != nil && visited[sig] {
			continue
		}
		// Nor one that would stop at once at the session's or the week's limit.
		as := store.Agent{SessionID: x.ID, Kind: cand.Kind, Model: cand.Model}
		if !candidateHasQuota(x, cand, poolUsed) || r.overStop(ctx, as, r.budgetOf(ctx, as), 0, 0) != "" {
			continue
		}
		return cand, true
	}
	return settings.FallbackTarget{}, false
}

func (r *Registry) matchingChainLocked(x store.Session, a store.Agent, cfg settings.Fallback) []settings.FallbackTarget {
	// 1. Per-role override in an Orchestra team takes precedence.
	if x.Team != nil && a.Role != "" {
		if m, ok := x.Team.Member(a.Role); ok && len(m.Fallback) > 0 {
			out := make([]settings.FallbackTarget, 0, len(m.Fallback))
			for _, f := range m.Fallback {
				out = append(out, settings.FallbackTarget{
					Kind: f.Kind, Model: f.Model, Effort: f.Effort, Mode: f.Mode,
				})
			}
			return out
		}
	}

	// 2. Specific model match in global Fallback rules (exact or case-insensitive substring,
	//    so "opus" matches "claude-opus-4-6" and "carbon" matches "gemini-4-carbon").
	effModel := strings.ToLower(r.effectiveModel(a))
	var wildcard []settings.FallbackTarget
	for _, rule := range cfg.Rules {
		if !strings.EqualFold(rule.FromKind, a.Kind) {
			continue
		}
		fm := strings.ToLower(strings.TrimSpace(rule.FromModel))
		if fm == "" {
			if len(wildcard) == 0 {
				wildcard = rule.Chain
			}
			continue
		}
		if effModel != "" && (effModel == fm || strings.Contains(effModel, fm)) {
			return rule.Chain
		}
	}
	return wildcard
}

func candidateHasQuota(x store.Session, cand settings.FallbackTarget, poolUsed map[string]float64) bool {
	var pool string
	switch cand.Kind {
	case "claude":
		pool = "claude"
	case "agy":
		pool = agent.AgyPool(cand.Model)
	case "codex":
		pool = agent.CodexPool
	default:
		return true // opencode doesn't report a 5h meter
	}
	used, known := poolUsed[pool]
	if !known {
		return true
	}
	threshold := 95.0
	if x.Factory != nil && x.Factory.Enabled {
		if cand.Kind == "claude" && x.Factory.ClaudeCapPct > 0 && x.Factory.ClaudeCapPct < threshold {
			threshold = x.Factory.ClaudeCapPct
		} else if cand.Kind == "agy" && x.Factory.AgyCapPct > 0 && x.Factory.AgyCapPct < threshold {
			threshold = x.Factory.AgyCapPct
		}
	}
	return used < threshold
}

func (r *Registry) executeRelayLocked(ctx context.Context, x store.Session, a store.Agent, cand settings.FallbackTarget, reason string, auto bool) (store.Agent, error) {
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return store.Agent{}, err
	}

	// Find any open handoff for this worker (or one that just closed within 5s
	// when a pane crashed inside Reconcile) so Orchestra waiters never break.
	nowUnix := r.d.Now().Unix()
	var adopt *Handoff
	for _, h := range r.handoffs {
		if h.Session != x.ID || h.To != a.ID {
			continue
		}
		if h.open() || (h.State == HandEnded && nowUnix-h.DoneAt <= 5) {
			adopt = h
		}
	}

	handoffText := ""
	if adopt != nil {
		handoffText = adopt.Text
	}
	roleBrief := ""
	if x.Team != nil && a.Role != "" {
		if m, ok := x.Team.Member(a.Role); ok {
			roleBrief = m.Brief
		}
	}

	briefText := r.buildRelayBriefLocked(ctx, x, a, handoffText, reason)
	// Preserve room for the role brief so FirstMessage stays under maxMessage.
	if roleBrief != "" && len(roleBrief)+len(briefText)+4 > maxMessage {
		avail := max(400, maxMessage-len(roleBrief)-4)
		briefText = clip(briefText, avail)
	}

	// Don't carry over an outgoing provider's custom stop cap if switching providers
	// (e.g. Claude 65% cap shouldn't clamp Agy 80% Factory cap); let Factory/default apply.
	var warnPct, stopPct, weekWarnPct, weekStopPct, accountStopPct, stopUSD *float64
	var stopTokens *int64
	if strings.EqualFold(a.Kind, cand.Kind) {
		warnPct, stopPct = a.WarnPct, a.StopPct
		weekWarnPct, weekStopPct = a.WeekWarnPct, a.WeekStopPct
		accountStopPct = a.AccountStopPct
		stopTokens, stopUSD = a.StopTokens, a.StopUSD
	} else {
		warnPct = a.WarnPct
		weekWarnPct = a.WeekWarnPct
	}

	cwd := a.Cwd
	if cwd == "" {
		cwd = proj.Root
	}
	next, err := r.addAgentLocked(ctx, x, proj, AddOpts{
		Kind:             cand.Kind,
		Model:            cand.Model,
		Effort:           specEffort(cand.Kind, cand.Model, cand.Effort),
		Mode:             cand.Mode,
		Role:             a.Role,
		Brief:            roleBrief,
		Task:             briefText,
		ExistingCwd:      cwd,
		ExistingWorktree: a.Worktree,
		ExistingBranch:   a.Branch,
		WarnPct:          warnPct,
		StopPct:          stopPct,
		WeekWarnPct:      weekWarnPct,
		WeekStopPct:      weekStopPct,
		AccountStopPct:   accountStopPct,
		StopTokens:       stopTokens,
		StopUSD:          stopUSD,
	})
	if err != nil {
		return store.Agent{}, err
	}

	r.relayedFrom[a.ID] = true

	// Record lineage for cycle & hop protection.
	prevChain := r.relayLineage[a.ID]
	visited := map[string]bool{
		relaySig(a.Kind, r.effectiveModel(a)): true,
		relaySig(cand.Kind, cand.Model):       true,
	}
	hops := 1
	if prevChain != nil {
		for k := range prevChain.visited {
			visited[k] = true
		}
		if auto {
			hops = prevChain.hops + 1
		}
	}
	r.relayLineage[next.ID] = &relayChain{hops: hops, visited: visited}

	// Re-point open Orchestra handoff to the replacement agent seamlessly.
	if adopt != nil {
		var snapshot Handoff
		r.hset(func() {
			adopt.To = next.ID
			adopt.Kind = next.Kind
			adopt.State = HandStarting
			adopt.Reason = ""
			adopt.DoneAt = 0
			snapshot = *adopt
		})
		r.saveHandoff(ctx, snapshot)
	}

	// Broadcast concise relay notice in the session Mailbox (visible in MemoryPanel & Morning Report).
	fromLabel := formatAgentLabel(a.Kind, r.effectiveModel(a))
	toLabel := formatAgentLabel(cand.Kind, cand.Model)
	rolePrefix := ""
	if a.Role != "" {
		rolePrefix = a.Role + ": "
	}
	now := r.d.Now()
	_ = r.d.Store.AddTeamMessage(ctx, store.TeamMessage{
		ID:      "msg-" + Short(NewULID(now)),
		Session: x.ID,
		From:    "tofu",
		To:      "all",
		Body:    fmt.Sprintf("Relay (%s%s → %s): %s. Replacement agent started in the same workspace.", rolePrefix, fromLabel, toLabel, reason),
		At:      now.Unix(),
	})

	r.publish(ctx, EventUpdated, x.ID)
	return next, nil
}

func formatAgentLabel(kind, model string) string {
	if model == "" {
		return kind
	}
	return kind + "/" + model
}

func (r *Registry) buildRelayBriefLocked(ctx context.Context, x store.Session, a store.Agent, handoffText, reason string) string {
	var b strings.Builder
	fromLabel := formatAgentLabel(a.Kind, r.effectiveModel(a))
	fmt.Fprintf(&b, "[Tofu Relay Handoff] You are taking over for %s", fromLabel)
	if a.Role != "" {
		fmt.Fprintf(&b, " (role: %s)", a.Role)
	}
	fmt.Fprintf(&b, ", which stopped because: %s.\n", reason)
	b.WriteString("You are in the exact same working directory/worktree. Continue seamlessly without redoing work already completed on disk.\n")

	// Extract last user prompt & last assistant progress from outgoing transcript (0 LLM calls).
	lastUser, lastAssistant := r.transcriptRelayTailLocked(ctx, a)

	task := strings.TrimSpace(handoffText)
	if task == "" {
		task = strings.TrimSpace(lastUser)
	}
	if task == "" {
		task = strings.TrimSpace(a.Task)
	}
	if task != "" {
		b.WriteString("\n## Current Task\n")
		b.WriteString(clip(task, 2500))
		b.WriteByte('\n')
	}

	if lastAssistant != "" {
		b.WriteString("\n## Last Progress From Previous Agent\n")
		b.WriteString(clip(lastAssistant, 1800))
		b.WriteByte('\n')
	}

	if gitSummary := relayGitSummary(ctx, a.Cwd); gitSummary != "" {
		b.WriteString("\n## Current Workspace State (git)\n")
		b.WriteString(gitSummary)
		b.WriteByte('\n')
	}

	if x.Team != nil {
		b.WriteString("\nCheck `tofu mem search`, `.tofu/specs/`, `tofu tasks ready`, and `tofu team` if needed, then finish this task cleanly.")
	} else {
		b.WriteString("\nCheck `tofu mem search` and `.tofu/specs/` if present, then finish this task cleanly.")
	}
	return clip(b.String(), maxMessage-400)
}

func (r *Registry) transcriptRelayTailLocked(ctx context.Context, a store.Agent) (lastUser, lastAssistant string) {
	src, _, err := r.source(ctx, a, "")
	if err != nil || src.Path == "" {
		return "", ""
	}
	p, err := transcript.Before(src, -1, 60)
	if err != nil {
		return "", ""
	}
	var assistantParts []string
	for _, it := range p.Items {
		switch it.Kind {
		case agent.ItemUser:
			if t := strings.TrimSpace(it.Text); t != "" {
				lastUser = t
				assistantParts = assistantParts[:0]
			}
		case agent.ItemText:
			if t := strings.TrimSpace(it.Text); t != "" {
				assistantParts = append(assistantParts, t)
			}
		}
	}
	if len(assistantParts) > 0 {
		joined := strings.Join(assistantParts, "\n")
		if len(joined) > 1800 {
			joined = "…" + joined[len(joined)-1800:]
		}
		lastAssistant = joined
	}
	return lastUser, lastAssistant
}

func relayGitSummary(ctx context.Context, cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	run := func(args ...string) string {
		cmd := exec.CommandContext(tctx, "git", args...)
		cmd.Dir = cwd
		cmd.Env = gitenv.Env()
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return ""
		}
		return strings.TrimSpace(out.String())
	}
	if run("rev-parse", "--is-inside-work-tree") == "" {
		return ""
	}
	var parts []string
	if st := run("status", "--short"); st != "" {
		parts = append(parts, clip(st, 600))
	}
	if diff := run("diff", "--stat"); diff != "" {
		parts = append(parts, clip(diff, 600))
	}
	return strings.Join(parts, "\n")
}
