# 0002: One multiplexer session per agent session

- **Status:** Accepted
- **Date:** 2026-12-13
- **Supersedes:** the session-per-project layout in DESIGN §8.4 (v0.3)

## Context

DESIGN v0.3 put each project in one multiplexer session (`tofu-<project>`) with one window per agent.
Phase 0/1 testing on psmux 3.4.0 found two problems with that:

1. **No grouped sessions.** `new-session -t <target>` makes an unrelated session. A session has a single current
   window, so two clients viewing different agents of the same project (phone on A, desktop on B) would keep switching
   each other's view.
2. **Pane IDs are per session.** Every psmux session numbers its panes from `%1`. A bare `send-keys -t %1` went to
   whichever session was most recent, which in testing meant text typed into the wrong agent. `session:%1` is rejected.

## Decision

- Every Tofu session gets its own multiplexer session `tofu-<project>-<sid6>`, with a single window `<agent>-<sid6>`.
- `Backend` methods that send input or capture (`SendKeys`, `SendText`, `Capture`) take the **session name** as the
  target, never a pane ID. Pane IDs are stored for display only.
- `NewWindow`/`KillWindow` become `NewSession`/`KillSession`. `AttachCommand(session)` attaches straight to it,
  so no `select-window` is needed.
- tmux uses the same layout, to keep a single code path.

## Consequences

- Viewers never collide, and input can't land in the wrong agent.
- In plain `psmux ls` you see one session per agent instead of one per project. The `tofu-<project>-` prefix keeps
  them grouped when sorted.
- Discovery (§8.4) matches stored sessions by multiplexer session name, and the name holds the sid6.
- An integration test (`TestRealBackendTargetsTheRightSession`) guards the targeting rule.
