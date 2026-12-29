# ADR 0039: Inbox-First Triage Flow, Zero-Token Catch-Up, Review Loop Caps, Auto Remote Fleet Dispatch & 180-Day Efficiency Audit

- **Status:** Accepted
- **Date:** 2026-12-29
- **Release:** v0.31.0

## Context

As users run more parallel agents across solo sessions, Orchestra squads, Factory runs, and paired Tailscale devices, daily friction clusters around six workflows:

1. **Sidebar clutter:** Grouping strictly by project mixes actionable sessions ("needs input", pending approvals, finished work) with quietly working or already-reviewed sessions.
2. **Keyboard triage speed:** Answering a permission prompt or replying to an agent and then manually hunting for the next waiting session slows rapid multi-agent triage.
3. **Context switching cost:** Returning to a session after being away requires scrolling through long transcripts just to remember the goal, touched files, plan progress, and check status.
4. **Unbounded multi-model review loops:** Two models (e.g., Coder ↔ Reviewer) can bounce back and forth indefinitely and exhaust a 5-hour subscription quota on minor style disagreements.
5. **Manual remote handoff relays:** Cross-device handoffs over Tailscale previously required manual Inbox clicks to dispatch and sync replies even when the target machine was online.
6. **Short history and invisible quota waste:** 30-day session pruning discarded multi-month usage history needed to spot over-provisioned models or loop hotspots, while media attachments still needed lean pruning.

All solutions must strictly preserve `AGENTS.md` Hard Rule #1 (**window, not a harness** — zero hidden LLM proxy calls, zero credential access) and ADR 0019 (daemons never store each other's tokens).

## Decisions

### 1. DB-Synced Session Triage (`pinned`, `snoozed_until`, `settled`) & Inbox-First Sidebar
- Add SQLite migration adding `pinned`, `snoozed_until`, and `settled` columns to `sessions`.
- Expose them on `store.Session` and `PATCH /api/v1/sessions/{s}` so Desktop, Laptop, and Phone PWA stay synchronized via `/events`.
- **Auto-resurface:** When an agent inside a settled session transitions to `needs_input`, finishes a new turn (`attention = true`), receives direct user input, or creates a pending approval/remote handoff, automatically clear `settled = false`. Opening a session (`POST /sessions/{s}/seen`) clears expired `snoozed_until` timestamps.
- **Auto-settle on clean merge:** When a worktree merges cleanly via `POST /api/v1/projects/{p}/worktrees/{name}/merge` or `POST /internal/team/merge` and no working/needs-input agents, open handoffs, or open session-linked task cards remain, mark `settled = true`.
- Default the Sidebar to **Inbox** mode (with an instant `Inbox | Projects` toggle persisted in `localStorage`), bucketing live sessions into **Pinned**, **Needs you**, collapsible **Working**, collapsible **Snoozed** (auto-waking when `now >= snoozed_until`), and **Settled & history**, with quiet hover triage actions on `SessionRow`.

### 2. Ultra-Fast Keyboard Triage
- `Ctrl+Enter` (`Cmd+Enter` on macOS) in `Reader.svelte` and `Question.svelte` sends the message (or answers the active prompt) and jumps immediately to the next actionable target across paired devices (excluding snoozed and settled sessions).
- Global shortcuts in `App.svelte`: `Ctrl+Shift+P` (pin/unpin current session), `Ctrl+Shift+E` (settle current session and jump to next inbox item), `Alt+]` / `Alt+[` (next/previous inbox item across devices).

### 3. Zero-Token Deterministic Catch-Up
- Add `GET /api/v1/sessions/{s}/catchup` computed purely from local SQLite state, transcripts, git/worktree diff stats, open handoffs, and cached `.tofu/checks/` results — zero LLM calls.
- Render a quiet collapsible `CatchUpBar.svelte` in `SessionView.svelte` (Hobonichi hairline styling), auto-opened when returning after >5 minutes with new session activity or toggled from the header.
- Include an explicit opt-in **Deep recap** button that sends a recap prompt to the active agent only when clicked by the user.

### 4. Multi-Model Review Loop Cap (`max_review_loops`)
- Add `MaxReviewLoops *int` (`json:"max_review_loops,omitempty"`) on `store.Team`: `nil` defaults to `3`, `0` disables the cap, `1..10` sets an explicit cap.
- Enforce in `Registry.AskWithOpts`: after `cap` completed rounds since the last direct user message (repeated handoffs to a review/verify/audit/qa/check/test role or alternating ping-pong exchanges), hold round `N+1` in `HandApproval` with `Reason = "review_cap"`, surfaced in `tofu team ask`/`wait`, MCP `team_ask`/`team_wait`, `Inbox`, and `TeamAlertsFloat`.
- Expose the cap in `TeamEditor.svelte` (for both new and live teams) and document it in the bundled `tofu` skill (`v6`).

### 5. ADR 0019-Safe Auto Remote Fleet Dispatch
- Add opt-in `settings.teams.auto_remote_dispatch` (default `false`).
- Run a client-side `RemoteRelaySupervisor` (`web/src/lib/relay.ts`, wired into `state.svelte.ts`) that automatically calls `dispatchRemoteHandoff` for pending `remote` handoffs targeting an online paired device and syncs `completeRemoteHandoff` when the remote agent finishes.
- Guard every dispatch and sync with an in-flight deduplication set and failure backoff so duplicate SSE events never spawn double remote sessions. Peer tokens remain strictly on the user's client.

### 6. 180-Day History Retention & 0-Token Efficiency Audit
- Separate `sessions_retention_days` (default `180`, configurable `30` / `90` / `180` / `365` / `0` Forever) from `attachments_retention_days` (default `30`, configurable `7` / `14` / `30` / `90` / `0` Forever) in `config`, `settings`, `Registry.Watch`, and Settings UI.
- Add deterministic `daemon/internal/usage/audit.go`, `GET /api/v1/usage/audit?days=30|90|180&project=...`, `tofu audit` CLI, and an **Efficiency audit** panel in `UsageView.svelte` reporting model burn breakdown, over-provisioned heavy-tier runs, and loop/gate hotspots at 0 tokens.
- Provide two explicit opt-in 1-click prompt launchers (**Run Slop Audit** and **Turn Failures into Checks**) that start a user-initiated agent session only on explicit click.

## Consequences

- Daily multi-agent triage becomes keyboard-driven and calm across Desktop, Laptop, and Phone PWA without losing any live multiplexer/ACP processes.
- Review loops and token waste become visible and bounded without introducing any hidden model calls or violating ADR 0019's zero-trust daemon boundary.
