# ADR 0041: UX Clarity, Cat-First Navigation, Overlap-Free Cat Lounge, Seamless ACP Queue & 5h/Weekly Limits

## Status
Accepted (v0.33.0)

## Context
Live daily use highlighted five concrete UX friction points:
1. **Mid-turn send rejections (`409 Conflict`):** `acp_bridge.go` rejected `inputACP` with `409 Conflict: the agent is still working on the previous turn` whenever a user sent a follow-up while an ACP turn was active (or during SSE state lag / `'starting'`).
2. **Duplicate agent navigation:** Team sessions showed both the interactive Cat Lounge and a second horizontal `.tabs` bar underneath, adding visual clutter without adding capability.
3. **Overlapping Cat Lounge labels with 8–12 roles:** Fixed-width percentage layouts cramped 8+ workers in one row, while permanent `Napping` / `Reading` / `Ready` sticky notes and floating mid-edge task boxes collided with neighboring cats.
4. **Opaque subscription limits:** The toolbar chip (`≈ 7.6 %`) did not clearly separate whole-account 5-hour & weekly subscription usage from an individual agent's share and caps, and agents could only enforce 5-hour caps, not weekly caps.
5. **Mystery icon soup & internal jargon:** The `SessionView` header showed 7 unlabeled icons, `Sidebar` footer showed 5 unlabeled icons, and `MemoryPanel` exposed internal SQLite/CLI jargon (`FTS5`, `Add / upsert`, `tofu mem add --key`, 7 topic filter pills).

## Decision

### 1. Seamless Message Queueing
- **Daemon (`daemon/internal/session/acp_bridge.go`):** Added a per-`acpSession` FIFO slice `queued []string` guarded by `s.mu`. When `inputACP` arrives while `s.turnActive` is true (and no permission dialog is open), the prompt is appended to `s.queued` and returns `nil` (`200 OK`). Before clearing `s.turnActive`, the turn loop drains the next queued prompt cleanly (writing `WriteUser` and expanding attachments). `cancelACP`, `killACPLocked`, and `freshACPLocked` clear `s.queued` so cancelled work does not keep firing.
- **Web (`web/src/lib/components/Reader.svelte`):** Enqueues regular user messages while `agent.state === 'working' || agent.state === 'starting'`, and if a `409` ever returns `"still working"`, silently enqueues into `messageQueue` without showing an error banner.

### 2. Cat-First Navigation
- **SessionView + TeamBar + CatLounge:** When a team session has Cat Lounge open on desktop, the duplicate horizontal `.tabs` strip is removed. Clicking any live kitten switches directly to that agent, and clicking a standby kitten opens its role drawer to start it. `selectedAgentId` and `splitAgentId` are passed into `CatLounge.svelte` to highlight the active kitten cleanly.
- A single slim active-agent toolbar remains below Cat Lounge: a compact agent switcher dropdown appears only when Cat Lounge is collapsed/narrow or in a multi-agent Solo session (plus a discreet `+` button), with Model/Effort/Mode, Context, Limits (`BudgetMeter`), Split (when ≥2 live agents), and Terminal (PTY only) on the right.

### 3. Overlap-Free Cat Lounge (8–12 Roles)
- **`web/src/lib/lounge.ts` & `CatLounge.svelte`:** Added `maxRowCount` to `LoungeScene` and dynamic inner stage width `canvasW = Math.max(boxW, maxRowCount * 124)` inside a clean horizontal-scroll container, scaling SVG Bezier edges to `canvasW × boxH`.
- Removed permanent `Napping` / `Reading` / `Ready` / `Standby` text banners on resting cats (showing top bubbles only for `work`, `ask`/`urgent`, `err`, and `done`).
- Removed floating mid-edge text boxes (`→ ...`); active work text is shown inside the working kitten's own single bubble.
- Compacted role tags (`max-width: 108px` with ellipsis), revealed the role edit pencil only on hover/focus, highlighted `selectedAgentId`, and raised hovered/selected `z-index`.

### 4. Crystal-Clear 5-Hour & Weekly Limits (Account vs. Agent)
- **Daemon:** Added SQLite migration for `agents.week_warn_pct REAL` and `agents.week_stop_pct REAL`; wired `WeekWarnPct` and `WeekStopPct` through `store`, `config`, `settings`, `session` (`budgetOf`, `checkBudget`, `resetWindow`, `SetBudget`, `AddOpts`, `Member`, `relay`), and `api`. Warnings, auto-stops, and Agent Relay failover now trigger if either the 5-hour or weekly cap is reached with an explicit reason string (`"5h budget …% reached"` or `"weekly budget …% reached"`).
- **Web (`BudgetMeter.svelte`, `Alerts.svelte`, `UsageView.svelte`, `usage.ts`):** Replaced `≈ 7.6 %` with plain literal chip labels (`5h 7.6%`, `5h 7.6% / 25%`, `Wk 12% / 20%`, or `Limits`). Redesigned the popover into three clear sections: **Your account (all sessions)** with separate 5-hour and Weekly bars + reset times, **Used by this agent** with 5-hour share, weekly share, remaining cap, and tokens, and **Auto-stop limits for this agent** with 5-hour and Weekly warn/stop inputs. Exposed default 5-hour and Weekly limits in both Settings and Usage.

### 5. Unslop Navigation & Plain Copy
- **`SessionView.svelte` header:** Replaced 7 unlabeled icons with 4 labeled buttons (`Co-Pilot`/`Factory`, `Files`, `Notes`, `Preview`) plus a `⋯` More menu (`Catch-up summary`, `Export chat (Markdown)`, `Clone session`, `Relay agent to another model`, and `End session` / `Delete from history`).
- **`MemoryPanel.svelte`:** Renamed tabs to `Notes`, `Specs`, `Checks`, and `Messages`; replaced `"Search project memory (FTS5)…"` with `"Search notes…"`; replaced the 7 topic pill buttons with one inline `<select>`; replaced `"+ Add / upsert"` with `"+ New note"`; removed raw CLI flags from empty states.
- **`Sidebar.svelte`:** Replaced the unlabeled icon footer row with a clean, scannable 2-column labeled navigation grid.

## Consequences
- Sending follow-up messages mid-turn works without error banners or rejected sends.
- Teams with 8–12 roles stay completely readable and overlap-free in Cat Lounge without needing a second row of agent tabs.
- Users can track and cap both 5-hour and weekly consumption per agent and by default, while every primary workspace control has a clear literal label.
