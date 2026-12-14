# 0007: Claude hooks are async, so PermissionRequest can be observed

- **Status:** Accepted (user, 2026-12-14)
- **Date:** 2026-12-14

## Context

Phase 3 needs "this agent needs you" in the UI within 1 s. The spec used Claude's `Notification` hook. Measured on Claude Code 2.1.346, it
arrives about 6 s after the permission dialog opens (3 of 3 dialogs). `PermissionRequest` fires at once, but its output can approve or refuse the
request, and AGENTS.md rule 2 forbids hooks whose output can change decisions. `Stop` and `UserPromptSubmit`, already in the spec, can
influence Claude too.

Claude's docs say a hook with `"async": true` runs in the background and can't block. We tested it with hooks that *try* to interfere:

| Hook output | Registered normally | Registered with `async: true` |
|---|---|---|
| `PermissionRequest` → `allow` | approved the command | dialog stayed, nothing approved |
| `Stop` → `block` | kept Claude going 9 times | no effect |

## Decision

- `tofu integrate` registers every Claude hook with `"async": true`. `Interrupt` and `SessionEnd` are the exceptions: they have no decision
  output (and `Interrupt` ignores `async`).
- With that, `PermissionRequest` opens a wait and `PostToolUse` / `PostToolUseFailure` of the same tool closes it. `Notification` stays as fallback.
- `tofu hook` never prints and always exits 0. This protects the rule a second time if some version ignored `async`.
- agy is unchanged: only `SessionStart`, plus the statusline.

## Consequences

- States change within about 0.35 s for both agents.
- `PostToolUse` starts one short process (~50 ms) per tool call. It is async, so Claude doesn't wait for it.
- Async hooks can arrive out of order. Each report carries its start time, and an older one never undoes a newer turn change.
- A test fails if a hook is registered without `async`. Repeat the experiment above when Claude changes how hooks work.
