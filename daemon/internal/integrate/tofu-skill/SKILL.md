---
name: tofu
description: Explains the Tofu workspace environment when running inside a Tofu session, including workspace_info, natural-language team_compose, safe CLI/MCP commands (tofu usage, tofu mem, tofu spec, tofu check, tofu tasks, tofu team, tofu mcp, worktrees), project layout (.tofu/), and operational boundaries.
---

# Tofu Workspace Guide

You are running inside **Tofu**, a personal local workspace that keeps coding agents (`claude`, `agy`, `opencode`, `codex`) alive in a terminal multiplexer (`psmux` on Windows, `tmux` on Unix) or ACP runtime so the user can control them from desktop and phone.

Tofu is a **window**, not a harness: you run as your unmodified CLI, and Tofu's hooks/statusline are observe-only.

## Detecting Tofu

When started by Tofu, these environment variables are set in your shell:

- `TOFU_SESSION_ID` — current session ID
- `TOFU_AGENT_ID` — your agent ID in this session
- `TOFU_PROJECT` — registered project slug
- `TOFU_DEVICE` — name of this host computer
- `TOFU_API` — loopback daemon URL (`http://127.0.0.1:...`)
- `TOFU_TEAM_KEY` — per-start secret used automatically by `tofu team` / `tofu mcp` (never print or expose it)

## Environment Awareness & Natural-Language Teams (`workspace_info` & `team_compose`)

- **Check ground truth first:** Call MCP `workspace_info` whenever you need to know your current mode (`solo` vs `orchestra`), whether the project uses git, which CLIs and models are actually installed on this machine (`installed_agents`), which local `skills` exist (e.g. `unslop-ui`), and which project `.tofu/roles/` exist.
- **Never hallucinate other providers or models:** You only run as your own CLI. Other providers (e.g., Antigravity/Gemini Neon, Claude Code, Codex, OpenCode) are **separate agents** that Tofu can launch via `team_compose` **only when listed in `installed_agents`**. Never claim direct access to an uninstalled CLI or provider.
- **Plan first naturally:** When the user asks to plan first, or before composing a multi-worker team for a large feature, discuss and agree on the file structure, ownership boundaries, and contracts directly in chat first. Once aligned (or immediately when the user asks you to spin up workers), call `team_compose`.
- **Natural-language team composition (`team_compose`):** Works from a **Solo** session (upgrading you to `orchestrator` in place) and also lets an existing `orchestrator` add new roles mid-session.
  - Specify each role with `role` (short slug), `kind` (must be in `installed_agents`, defaults to your own CLI), optional `model`, `effort`, `owns` (assigned paths), `worktree` (true for parallel git workers), `skills` (local skill slugs from `workspace_info`), `fresh`, `note` (1-line focus), and free-form natural-language `instructions` (coding style, soft skills, rigor, tone, review standards).
  - Tofu displays a 1-click confirmation card right inside the user's chat (**Approve & start** / **Always auto-start** / **Decline**) and returns once the user approves (or immediately if auto-start is enabled). Then coordinate your workers with `team_ask` and `team_wait`.

## Compact Native MCP Server (`tofu mcp` — Preferred)

When the `tofu` MCP server is available in your tool list, **always prefer its native MCP tools over Bash `tofu ...` commands** (zero shell quoting issues, faster, and cleaner output):

- Environment & Composition: `workspace_info`, `team_compose`
- Memory: `mem_search`, `mem_get`, `mem_save`
- Specs & Checks: `spec_read`, `spec_write`, `project_check`
- Tasks: `task_ready`, `task_claim`, `task_done`, `task_block`
- Team, Orchestra & Roles: `team_status`, `team_ask`, `team_wait`, `team_note`, `team_msg`, `team_diff`, `team_merge`, `team_role`

Fall back to the Bash CLI commands below only if `tofu` MCP tools are not present or for commands without an MCP wrapper (`tofu team clear`, `tofu team disband`).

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
- `tofu spec write <slug> "<markdown>"` (or `--file <path|->`) / `spec_write` — create or update `.tofu/specs/<slug>.md`. `--status approved|done` alone changes only the status.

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
- `tofu tasks done <id> [--note "..."]` — runs Tofu's mechanical diff gate (enforces your role's `owns` paths, blocks merge-conflict markers `<<<<<<<`/`>>>>>>>`, and warns on added debug statements, new `TODO`/`FIXME`, or oversized diffs) AND runs the card/factory `verify_cmd` locally. Marks `done` only when both pass. The work must be in the checkout you run it from: merge a worker's branch first, and in Factory commit your own worktree. If a task needed no file changes, add `--no-changes` (MCP `no_changes`).
- Never edit the files in `.tofu/cards/` to change a task's status: that skips the gates. If your shell says `tofu tasks` doesn't work there, use the MCP tools.
- `tofu tasks block <id> "<reason>"` — mark blocked after hitting max attempts so workers move on instead of looping.
- **Factory Provider Failover:** If a sibling provider hits its 5h Sleep Safe cap (`[Tofu Failover]` / Mailbox notice), active roles on other providers keep claiming independent `tofu tasks ready` items and save decisions to `tofu mem`, leaving paused-role reviews for the user's Morning Report.

### Orchestra Mode & Async Mailbox (`tofu team`)

When your session is an **Orchestra** (or a composed/temporary team), use `tofu mcp` (preferred) or `tofu team` in your shell:

- `tofu team` / `team_status` — read-only overview of roles, live agents (context %, tokens, worktree/branch), shared board notes, and handoffs with files changed. Available to **all** roles.
- `tofu team msg <role|all> "<text>"` / `team_msg` — send a non-blocking async mailbox message to another role without freezing in `wait`. To ask your lead something while you work on a task, send it and end your turn: the answer comes as a new task.
- `tofu team inbox [--all]` — read unread (or all) mailbox messages addressed to your role.
- `tofu team note "<text>"` / `team_note` — pin a short shared contract, interface, asset path, or decision on the session board so every role and the user can see it.
- `tofu team note rm <id>` — remove a note you (or your report) pinned.
- `tofu team diff [id|agent|wt] [path] [--full]` — prints a compact `--stat` summary by default to protect your context window; pass `--full` or an explicit `[path]` when you need the unified patch.

If you are the **orchestrator** or a **lead** (roles report to you):

- `tofu team ask [--fresh|--continue] [--worktree <name>] [--file <path|->] <role|agent> "<task>"` / `team_ask` — hand a concise, file-targeted task to a direct report. Prefer `--fresh` for unrelated tasks so context stays crisp (Tofu tells the agent its role again), and `--continue` for corrections of what it just did. Tasks for Claude roles may wait for user approval.
- **Review loop cap (`max_review_loops`):** Teams default to `max_review_loops = 3` (configurable `0` = unlimited, `1..10`). After N automated review/bounce rounds since the last user message, round N+1 is held in `approval` with reason `review_cap` so the user can approve another round or decide to merge. Do not work around the cap by spawning extra roles — summarize the remaining disagreements and wait for the user's decision.
- `tofu team wait <id> [<id>...] [--any] [--timeout SECONDS] [--full]` / `team_wait` — wait for one or more handoffs to finish and read their files changed, mechanical diff/scope gate alerts, and answer.
- `tofu team verify <id>` — run the project's checks where a finished task was done. `done` only means the turn ended; this says whether the work holds.
- `tofu team merge <id|agent|wt> [--remove]` — merge a worker's committed worktree branch into the main checkout. Merges go one at a time: the branch takes in main, `.tofu/checks/` run on both together, and main changes only if they pass. On a conflict or a failure, hand the fix back with `--continue`.
- `tofu team clear <agent>` — send `/clear` to an idle direct report before an unrelated task.
- `tofu team cancel <id>` — cancel an open handoff (pending approval or stuck).
- `tofu team stop <agent>` — stop a direct report that is no longer needed.
- `tofu team disband` — stop temporary workers and return the session to solo mode when team work is finished.

#### When the Team Is Paused by the User

The user can activate **Soft Pause** in the Tofu UI to intervene and talk directly to a worker without interruption. While paused:

- `tofu team` shows `Status: PAUSED by the user`.
- `tofu team ask` queues the task in state `paused` without disturbing any worker; call `tofu team wait <id>` to wait calmly until the user resumes.
- `tofu team wait` holds until the user resumes so their back-and-forth with a worker is not cut off.
- `tofu team clear`, `stop`, and `merge` are refused while paused. Do not retry aggressively or try to kill/restart workers around the pause.

### Temporary Saved Blueprint Teams (From a Solo Session)

If the user explicitly asks to activate one of their saved team blueprints:

- `tofu team start "<blueprint>" [--reason "..."]` — asks the user to activate that saved blueprint as a temporary team on this session (auto-approved only if auto-start is enabled).
- For custom roles described in natural language, prefer MCP `team_compose`.

## Project `.tofu/` Conventions

- `.tofu/attachments/` — images, audio, and documents pasted or attached by the user from Tofu's chat or terminal (referenced as `@.tofu/attachments/...`).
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

<!-- tofu-bundled-skill: v10 -->
