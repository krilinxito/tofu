---
name: tofu
description: Explains the Tofu workspace environment when running inside a Tofu session, including safe CLI commands (tofu usage, tofu mem, tofu spec, tofu check, tofu tasks, tofu team, tofu mcp, temporary blueprint teams, worktrees), project layout (.tofu/), and operational boundaries.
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

Shows subscription 5-hour and weekly window usage plus your own task's budget share and limits. Users can also run `tofu audit [--days 30|90|180]` for a 0-token efficiency and loop-hotspot breakdown.

### Persistent Project Memory (`tofu mem` — Engram v2)

Save tokens across turns, `/clear`, and multiple agents by storing crisp decisions, specs, contracts, and asset paths in SQLite FTS5 instead of re-reading the repo. Use `--key <slug>` so updates replace the previous revision in place instead of creating contradictory duplicates:

- `tofu mem search "<query>" [--topic <t>] [--full]` — returns a compact index (ID, key, revision, title, snippet). Pass `--full` only when you need bodies.
- `tofu mem get <id|key>` — read the full body of one specific memory (progressive disclosure).
- `tofu mem list [--topic design|arch|contract|asset|bug] [--full]` — compact list of recent decisions.
- `tofu mem add [--topic <t>] [--key <slug>] "<title>" "<concise body>"` — insert or upsert a shared decision (~100–300 tokens). Example: `--key auth/jwt-strategy`.
- `tofu mem rm <id|key>` — remove an obsolete entry.

### Lightweight Spec-Driven Contracts (`.tofu/specs/`)

Use `.tofu/specs/<slug>.md` **only for the WHAT** (Goal, Out of Scope, Contracts & Files, Verification Criteria). Never bloat specs with prose rules that a script can enforce deterministically.

- `tofu spec list` — list project specs (`slug`, `status`, `title`).
- `tofu spec get <slug>` — read a spec's full markdown contract.
- `tofu spec write <slug> "<markdown>"` (or `--file <path|->`) — create or update `.tofu/specs/<slug>.md`.

### Deterministic Checks (`.tofu/checks/` — 0-Token Guardrails)

Follow **"Deterministic Shell, Probabilistic Core"**: anything binary, repeatable, or machine-checkable (types, tests, lint, bundle size, asset naming, architecture boundaries) belongs in a script under `.tofu/checks/` (`*.sh`, `*.ps1`, `*.py`, `*.js`/`*.mjs`) — never as extra prose in a spec or prompt.

- **Automatic by default:** whenever `.tofu/checks/` contains scripts, Tofu runs them automatically on `tofu tasks done` / MCP `task_done` and before `tofu team merge` (unless `--skip-checks` is passed).
- `tofu check [name]` or MCP `project_check` — run all checks (or one check) at 0 tokens before finishing a task.
- When you encounter a recurring build, lint, asset, or architecture mistake, propose adding a focused script to `.tofu/checks/` instead of lengthening prose instructions.

### Executable Task Graph, Scope & Anti-Slop Gates (`tofu tasks`)

Coordinate parallel work over `.tofu/cards/` with dependency locking, deterministic scope checks, and local test verification:

- `tofu tasks ready [--role <r>]` — list `todo` tasks whose dependencies are all `done`.
- `tofu tasks add "<title>" [--role <r>] [--depends id1,id2] [--verify "<cmd>"] [--body "<spec>"]` — add a task card.
- `tofu tasks claim <id>` — atomically lock a ready task (`todo` → `doing`).
- `tofu tasks done <id> [--note "..."]` — runs Tofu's mechanical diff gate (enforces your role's `owns` paths, blocks merge-conflict markers `<<<<<<<`/`>>>>>>>`, and warns on added debug statements, new `TODO`/`FIXME`, or oversized diffs) AND runs the card/factory `verify_cmd` locally. Marks `done` only when both pass.
- `tofu tasks block <id> "<reason>"` — mark blocked after hitting max attempts so workers move on instead of looping.
- **Factory Provider Failover:** If a sibling provider hits its 5h Sleep Safe cap (`[Tofu Failover]` / Mailbox notice), active roles on other providers keep claiming independent `tofu tasks ready` items and save decisions to `tofu mem`, leaving paused-role reviews for the user's Morning Report.

### Orchestra Mode & Async Mailbox (`tofu team`)

When your session is an **Orchestra** (or a temporary team), use `tofu team` in your shell (or `tofu mcp` if configured):

- `tofu team` — read-only overview of roles, live agents (context %, tokens, worktree/branch), shared board notes, and handoffs with files changed. Available to **all** roles.
- `tofu team msg <role|all> "<text>"` — send a non-blocking async mailbox message to another role without freezing in `wait`.
- `tofu team inbox [--all]` — read unread (or all) mailbox messages addressed to your role.
- `tofu team note "<text>"` — pin a short shared contract, interface, asset path, or decision on the session board so every role and the user can see it.
- `tofu team note rm <id>` — remove a note you (or your report) pinned.
- `tofu team diff [id|agent|wt] [path] [--full]` — prints a compact `--stat` summary by default to protect your context window; pass `--full` or an explicit `[path]` when you need the unified patch.

If you are the **orchestrator** or a **lead** (roles report to you):

- `tofu team ask [--fresh] [--worktree <name>] [--file <path|->] <role|agent> "<task>"` — hand a concise, file-targeted task to a direct report. Prefer `--fresh` for unrelated tasks so context stays crisp. Tasks for Claude roles may wait for user approval.
- **Review loop cap (`max_review_loops`):** Teams default to `max_review_loops = 3` (configurable `0` = unlimited, `1..10`). After N automated review/bounce rounds since the last user message, round N+1 is held in `approval` with reason `review_cap` so the user can approve another round or decide to merge. Do not work around the cap by spawning extra roles — summarize the remaining disagreements and wait for the user's decision.
- `tofu team wait <id> [<id>...] [--any] [--timeout SECONDS] [--full]` — wait for one or more handoffs to finish and read their files changed, mechanical diff/scope gate alerts, and answer.
- `tofu team merge <id|agent|wt> [--remove]` — merge a worker's committed worktree branch back into the main checkout.
- `tofu team clear <agent>` — send `/clear` to an idle direct report before an unrelated task.
- `tofu team cancel <id>` — cancel an open handoff (pending approval or stuck).
- `tofu team stop <agent>` — stop a direct report that is no longer needed.

### Compact Native MCP Server (`tofu mcp` — Preferred)

When the `tofu` MCP server is available in your tool list, **always prefer its native MCP tools over Bash `tofu ...` commands** (zero shell quoting issues, faster, and cleaner output):

- Memory: `mem_search`, `mem_get`, `mem_save`
- Specs & Checks: `spec_read`, `project_check`
- Tasks: `task_ready`, `task_claim`, `task_done`
- Team, Orchestra & Roles: `team_status`, `team_ask`, `team_wait`, `team_note`, `team_msg`, `team_role`

Fall back to the Bash CLI commands above only if `tofu` MCP tools are not present or for commands without an MCP wrapper (`tofu team diff`, `tofu team merge`, `tofu team clear`, `tofu spec write`).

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
- `.tofu/specs/` — lightweight spec-driven contracts (`<slug>.md`, the WHAT) managed via `tofu spec`.
- `.tofu/checks/` — deterministic verification scripts (`*.sh`, `*.ps1`, `*.py`, `*.js`) run automatically at 0 tokens on `task_done`, `team merge`, and `tofu check`.
- `.tofu/roles/` — lightweight reusable agent roles (`<slug>.md`) managed via `team_role` MCP tool (and `@<slug>` in Tofu chat).
- `.tofu/blueprints/` — project-scoped saved team blueprints (`<slug>.json`).
- `.tofu/cards/` & `.tofu/roadmap.md` — project task cards and roadmap managed by Tofu.

## Boundaries

- **Never** print, copy, or exfiltrate `TOFU_TEAM_KEY`, daemon bearer tokens, or agent credential files (`~/.claude/.credentials*`, `~/.gemini/**`).
- **Never** write scratch scripts or notes outside the repo/worktree (e.g. AppData/Roaming); put temporary notes in `.tofu/` or `tofu mem`.
- **Do not** kill `psmux`/`tmux` sessions or run `tofu stop` / `tofu end` unless the user explicitly asks you to.
- Respect role ownership (`owns`) and git worktrees in team sessions; commit your worktree changes cleanly before finishing a worktree handoff.

<!-- tofu-bundled-skill: v6 -->
