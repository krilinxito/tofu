# 0030: Customizable Orchestra layout, floating approvals, soft pause, and default `tofu` skill

## Status
Accepted (DESIGN v0.26). Amends ADR 0013, ADR 0024, ADR 0028, and ADR 0029.

## Context
Real-world usage of Orchestra mode surfaced four usability gaps:
1. **Rigid Orchestra panel & unreachable approvals.** `TeamBar` was fixed above the chat with only an all-or-nothing collapse toggle and no scroll cap. Collapsing the node graph also hid pending Claude approvals, and expanding it with several cards could push approvals or the chat off-screen.
2. **Interruptions during human intervention.** When the user stepped in to guide a worker directly, pressing `Escape` or finishing a turn closed the worker's handoff immediately and woke `tofu team wait` in the orchestrator, which then dispatched new tasks (`ask`), cleared, or stopped the worker mid-conversation.
3. **No built-in agent knowledge of Tofu.** Agents had no default skill explaining what Tofu is, what `TOFU_*` environment variables mean, or what safe CLI commands (`tofu usage`, `tofu team`, `tofu team start/disband`, `.tofu/attachments/`) exist.
4. **Duplicate pasted images in chat.** On Windows WebView2/Chromium, `extractMatching` read both `dt.items` (`item.getAsFile()`) and `dt.files`, deduplicating with `lastModified`. Because synthetic clipboard `File` instances get distinct `Date.now()` timestamps, pasting one image attached two identical copies.

## Decision
1. **Customizable Orchestra layout & movable floating approvals card.**
   - `TeamBar` supports docking at **top**, **left**, **right**, or popped out as a **draggable, corner-resizable floating panel**, with vertical and horizontal splitters (`Resizer` extended with `axis: 'x' | 'y'`) and an independent **Graph** visibility toggle, all persisted in `localStorage`.
   - Actionable session notifications (pending Claude handoff approvals, remote handoffs, and temporary blueprint activation requests) render in a dedicated **draggable floating card** (`TeamAlertsFloat`) clamped inside the viewport with a scrollable body and compact pill minimize mode, always reachable even when the node graph is collapsed.
2. **Team Soft Pause (`POST /api/v1/sessions/{s}/team/pause`, `Team.paused`).**
   - Toggling **Pause** sets `Team.paused = true` without sending `Escape` to running workers (other agents finish their current turn peacefully).
   - While paused:
     - `settleHandoff` does not close active handoffs as `done` and `WaitMany` holds so the user can stop and converse with any worker without waking the orchestrator prematurely.
     - `tofu team ask` queues new handoffs in state `paused` (`HandPaused`) without spawning or typing into workers; `giveTask` holds queued worker tasks; `tofu team clear`, `stop`, and `merge` return `409 Conflict`.
   - Clicking **Resume** releases `HandPaused` handoffs (routing Claude roles to `HandApproval` unless `claude_auto` is on), delivers held queued tasks, settles workers that finished while paused, and wakes waiters.
   - Fully compliant with DESIGN §20: Tofu never drives agents or injects prompts; it only gates its own `tofu team` API at the user's explicit request.
3. **Default English `tofu` skill installed automatically.**
   - A concise English `SKILL.md` (`tofu`) is embedded in `daemon/internal/integrate` and installed by default into `~/.claude/skills/tofu/SKILL.md` and `~/.gemini/config/skills/tofu/SKILL.md` during `tofu integrate` and on daemon startup for installed agents.
   - Bundled skills carry a `<!-- tofu-bundled-skill: ... -->` marker so Tofu updates only its own bundled copy (backing up to `*.tofu.bak`) and removes only its own copy on `tofu integrate --remove`, leaving user-authored custom `tofu` skills untouched. Symlinks are refused.
4. **Clipboard deduplication fix.**
   - `extractMatching` prefers `dt.items` when file items are present (falling back to `dt.files` only when `dt.items` has no file entries) and deduplicates without `lastModified`.

## Consequences
- Users can arrange the Orchestra graph/panel freely and answer approvals from anywhere on screen without leaving the session.
- Stepping in to redirect a worker no longer races against the orchestrator or leads.
- Every Claude and Antigravity agent gains a clear, native understanding of Tofu out of the box, editable or removable by the user like any other skill.
