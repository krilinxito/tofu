# ADR 0035: Configurable Agent Relay / Fallback Chains

**Status:** Accepted  
**Date:** 2026-12-23  

## Context
Users running two or more coding subscriptions (e.g. Claude Code Opus/Sonnet + Antigravity `agy` Carbon/Neon + Codex/OpenCode) want an agent that hits its 5-hour quota cap, stops with an error, or exits unexpectedly mid-task to hand off seamlessly to a user-chosen backup provider/model that still has tokens — both in **Factory Mode** overnight and interactively in **Co-Pilot Mode**.

## Decision
Add user-configurable **Fallback Chains** (`settings.Fallback` + optional per-role `Member.Fallback` override) and a pool-aware **Agent Relay** engine (`daemon/internal/session/relay.go`, `POST /api/v1/sessions/{s}/agents/{a}/relay`):

1. **Configuration:**
   - `settings.Fallback` holds `mode` (`"off"` | `"factory"` | `"both"`), `on_quota` (5h budget/Sleep Safe cap), `on_error` (CLI error or unexpected crash while active), `max_hops` (`1..4`, default `2`), and ordered `rules` (`from_kind` + optional substring/exact `from_model` → ordered `chain` of `{kind, model, effort, mode}`).
   - Orchestra roles may optionally specify `Member.Fallback` to override global rules for that role.
2. **Pool-Aware Candidate Selection & Anti-Loop Guards:**
   - Before spawning a candidate, Tofu checks that its CLI is installed on the host and queries `LatestQuota()` for its 5h pool (`claude`, `agy-gemini`, or `agy-3p` via `agent.AgyPool(model)`). Candidates whose pool is already at or above the Factory cap (or `95%`) are skipped automatically.
   - Each agent lineage tracks visited `(kind, model)` signatures and hop count (`max_hops`), preventing cycles or runaway loops. Soft-paused teams are never auto-relayed.
   - If no candidate is configured or has free quota when a 5h cap triggers, Tofu falls back to ADR 0031's sibling provider failover broadcast (`onProviderPausedLocked`).
3. **Zero-Extra-LLM Context Transfer & Orchestra Continuity:**
   - The replacement launches as an unmodified official CLI in the **exact same working directory / git worktree** (`ExistingCwd` / `ExistingWorktree` / `ExistingBranch`), inheriting the role and adopting any open Orchestra handoff (`h.To = next.ID`, `h.Kind = next.Kind`, `h.State = HandStarting`) so `tofu team wait` continues uninterrupted.
   - Its initial prompt is a compact **Relay Brief** assembled locally by Tofu from the pending task/handoff, the last snippet of the outgoing transcript, live `git status --short` + `git diff --stat`, and pointers to `tofu mem` / `.tofu/specs/` / `tofu tasks`.
   - Every relay posts a single concise note to the session Mailbox for visibility in Co-Pilot and the Morning Report.
4. **Compliance with DESIGN §20 ("Window, not a harness"):**
   - Never touches credentials, never rotates multiple accounts of the same provider, never proxies model APIs, never runs hidden system prompts, and acts only on rules explicitly configured or clicked by the user under strict hop and quota caps.
