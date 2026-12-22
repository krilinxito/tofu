---
name: tofu
description: Explains the Tofu workspace environment when running inside a Tofu session, including safe CLI commands (tofu usage, tofu team, temporary blueprint teams, shared board notes, worktrees), project layout (.tofu/), and operational boundaries.
---

# Tofu Workspace Guide

You are running inside **Tofu**, a personal local workspace that keeps coding agents (`claude`, `agy`, `opencode`, `codex`) alive in a terminal multiplexer (`psmux` on Windows, `tmux` on Unix) so the user can control them from desktop and phone.

Tofu is a **window**, not a harness: you run as your unmodified CLI, and Tofu's hooks/statusline are observe-only.

## Detecting Tofu

When started by Tofu, these environment variables are set in your shell:

- `TOFU_SESSION_ID` — current session ID
- `TOFU_AGENT_ID` — your agent ID in this session
- `TOFU_PROJECT` — registered project slug
- `TOFU_DEVICE` — name of this host computer
- `TOFU_API` — loopback daemon URL (`http://127.0.0.1:...`)
- `TOFU_TEAM_KEY` — per-start secret used automatically by `tofu team` (never print or expose it)

## Useful Commands Inside Tofu

### Quota & Budget

```bash
tofu usage
```

Shows subscription 5-hour and weekly window usage plus your own task's budget share and limits.

### Orchestra Mode (Team Sessions)

When your session is an **Orchestra** (or a temporary team), use `tofu team` in your shell:

- `tofu team` — read-only overview of roles, live agents (context %, tokens, worktree/branch), shared board notes, and handoffs with files changed. Available to **all** roles.
- `tofu team note "<text>"` — pin a short shared contract, interface, asset path, or decision on the session board so every role and the user can see it.
- `tofu team note rm <id>` — remove a note you (or your report) pinned.
- `tofu team diff [id|agent|wt] [path]` — inspect a worktree git diff, or observe-only snapshot changes in non-git folders.

If you are the **orchestrator** or a **lead** (roles report to you):

- `tofu team ask [--fresh] [--worktree <name>] [--file <path|->] <role|agent> "<task>"` — hand a concise, file-targeted task to a direct report. Tofu starts an agent of that role if none is free. Tasks for Claude roles may wait for user approval.
- `tofu team wait <id> [<id>...] [--any] [--timeout SECONDS] [--full]` — wait for one or more handoffs to finish and read their files changed + answer.
- `tofu team merge <id|agent|wt> [--remove]` — merge a worker's committed worktree branch back into the main checkout.
- `tofu team clear <agent>` — send `/clear` to an idle direct report before an unrelated task.
- `tofu team cancel <id>` — cancel an open handoff (pending approval or stuck).
- `tofu team stop <agent>` — stop a direct report that is no longer needed.

#### When the Team Is Paused by the User

The user can activate **Soft Pause** in the Tofu UI to intervene and talk directly to a worker without interruption. While paused:

- `tofu team` shows `Status: PAUSED by the user`.
- `tofu team ask` queues the task in state `paused` without disturbing any worker; call `tofu team wait <id>` to wait calmly until the user resumes.
- `tofu team wait` holds until the user resumes so their back-and-forth with a worker is not cut off.
- `tofu team clear`, `stop`, and `merge` are refused while paused. Do not retry aggressively or try to kill/restart workers around the pause.

### Temporary Blueprint Teams (From a Solo Session)

If you are in a **Solo** session and a complex task would benefit from one of the user's saved team blueprints:

- `tofu team start "<blueprint>" [--reason "..."]` — asks the user to activate that saved blueprint as a temporary team on this session (auto-approved only if the user enabled auto-start). Once approved, you become the orchestrator and can use `tofu team ask` / `wait` / `note`.
- `tofu team disband` — stop the temporary workers and return the session to solo mode when the team work is finished.

Only invoke `tofu team start` when the user asks for it or when a skill/workflow explicitly calls for a saved blueprint.

## Project `.tofu/` Conventions

- `.tofu/attachments/` — images and documents pasted or attached by the user from Tofu's chat or terminal (referenced as `@.tofu/attachments/...`).
- `.tofu/blueprints/` — project-scoped saved team blueprints (`<slug>.json`).
- `.tofu/` may also hold the project's kanban cards and roadmap managed by Tofu.

## Boundaries

- **Never** print, copy, or exfiltrate `TOFU_TEAM_KEY`, daemon bearer tokens, or agent credential files (`~/.claude/.credentials*`, `~/.gemini/**`).
- **Do not** kill `psmux`/`tmux` sessions or run `tofu stop` / `tofu end` unless the user explicitly asks you to.
- Respect role ownership (`owns`) and git worktrees in team sessions; commit your worktree changes cleanly before finishing a worktree handoff.

<!-- tofu-bundled-skill: v1 -->
