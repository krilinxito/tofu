# 0028: Team orchestration efficiency (worktrees, context hygiene, multi-wait, file traceability)

## Status
Accepted (DESIGN v0.23). Amends ADR 0024 and ADR 0025.

## Context
Real-world usage of Orchestra mode surfaced three recurring problems:
1. **Parallel workers collided and nobody knew who changed what.** All roles ran in the session's root folder, and `tofu team` showed only 60 characters of each task text. Both workers and the orchestrator spent extra turns running `git status`/`git diff` and re-reading files to figure out what other agents had done.
2. **Token burn and context confusion on reused workers.** Reusing an idle worker appended new tasks to its growing conversation indefinitely without clearing context. Combined with a brief encouraging long self-contained prompts, `high` effort defaults on workers, and up to 30k-character replies returned into the orchestrator's context, sessions burned tokens fast and confused workers with stale context.
3. **Serial waiting latency.** `tofu team wait <id>` accepted only a single handoff ID, blocking the orchestrator on one worker even when other parallel handoffs finished or failed earlier.

## Decision
All improvements remain strictly compliant with DESIGN §20 (observe-only hooks, no injected system prompts or tool definitions, no autonomous daemon driving, and Claude handoffs still wait for user approval by default):

1. **Optional git worktrees per role or handoff, plus commit/diff/merge workflow.**
   - `Member.worktree` (boolean, disallowed on `orchestrator`) gives each newly spawned agent of that role its own isolated git worktree and branch (`tofu/<role>-<short>`).
   - `tofu team ask --worktree <name>` lets a lead target or create a specific named worktree (validated through `project.WorktreePath`, S5).
   - Worktree role briefs instruct workers to commit changes on their branch before ending their turn. Completed worktree handoffs report `wt_commits`, `wt_dirty` (uncommitted warning), and `wt_stat` (`+N -M`).
   - `tofu team diff <id|agent|wt> [path]` (`GET /internal/team/diff`) and `tofu team merge <id|agent|wt> [--remove]` (`POST /internal/team/merge`) let leads review and merge committed branches safely (refusing uncommitted worktrees or removing a worktree with a live agent).
2. **Per-role 5h budgets (`Member.warn_pct` / `Member.stop_pct`).**
   - Each role (including the orchestrator) can specify optional `warn_pct` and `stop_pct` budgets in the team editor and blueprints, applied automatically whenever an agent of that role spawns.
3. **File traceability, context %, token visibility, and SQLite persistence.**
   - Completed handoffs record `files` (relative paths edited/written in that turn, extracted observe-only from the agent's transcript), `tokens`, `worktree`, `branch`, `reason`, and worktree stats.
   - Handoffs are persisted in a SQLite `handoffs` table (`ON DELETE CASCADE` on `sessions`) so team history and active handoffs survive daemon restarts.
   - `tofu team` (available read-only to all roles) displays each live agent's context window percentage, tokens used, and worktree/branch, plus each handoff's duration, tokens, worktree status, and files changed.
4. **Explicit context hygiene (`tofu team clear` / `ask --fresh`), `cancel`, pause reasons, and instant wait wakeup.**
   - `POST /internal/team/clear` (`tofu team clear <agent>`) lets a lead or the orchestrator type `/clear` into an idle `claude`/`agy` report without paying a process cold-start.
   - `tofu team ask --fresh` clears an idle report first, waits for the conversation switch (with a bounded grace fallback), and sends the role's brief plus the new task in a clean context. Tofu never clears an agent on its own.
   - `POST /internal/team/cancel` (`tofu team cancel <id>`) cancels an open handoff (e.g. pending Claude approval, freeing its `max` slot, or interrupting a stuck worker with `Escape`).
   - `HandNeeds` carries an explicit `reason` (`question`, `budget`, `auth`) so `tofu team wait` distinguishes budget caps and sign-in prompts from user questions.
   - `WaitMany` uses an internal wakeup channel instead of fixed 1-second polling.
5. **Multi-ID wait (`--any`), compact replies, `ask --file`, and full remote relay fidelity.**
   - `GET /internal/team/wait?ids=...&any=1` (`tofu team wait <id> [<id>...] [--any] [--full]`) waits for all listed handoffs (or the first to settle with `--any`), updating `waiting` for all pending roles while blocked.
   - `tofu team wait` prints duration, tokens, branch, worktree status, and `Files changed:` before the reply, clipping replies at 8,000 characters by default (with `--full` up to the 30,000-character daemon cap).
   - `tofu team ask --file <path|->` reads task text from a file or stdin to avoid shell-quoting friction.
   - Cross-device `dispatchRemoteHandoff` forwards the role's `model`, `effort`, `mode`, and `brief` to the remote session.
6. **Focused briefs and lighter worker defaults.**
   - Default templates use `gemini-4-neon-medium` for general workers instead of `high`.
   - The editable orchestrator and role briefs encourage short, file-targeted tasks, a shared plan file for multi-part work, brief structured answers, and read-only `tofu team` checks.
7. **First-class non-git support + optional 1-click local git init.**
   - Tofu never runs `git init` automatically or forces git.
   - For non-git projects (e.g. game/3D folders like Roblox), local handoffs take an observe-only disk snapshot before/after each turn (`files.TakeSnapshot`/`DiffSnapshot`) and merge disk changes into `Handoff.files`, capturing files created by shell scripts or external tools (Blender/Python/Rojo), not just `edit`/`write` calls.
   - `tofu team diff [id|agent|wt] [path]` falls back to snapshot file changes when a project has no git, and non-git briefs instruct the orchestrator to assign distinct folders/files to parallel workers.
   - The team editor explains clearly what is worth versioning locally (no GitHub needed: source code, scripts, UI, configs, plans) versus what stays local-only (secrets, caches, temp/lock files, and heavy binaries > 5 MB), with an explicit 1-click **Initialize local git** button (`POST /api/v1/projects/{p}/git-init`). `project.InitGit` writes a starter `.gitignore` if missing, excludes heavy binaries (> 5 MB) in `.git/info/exclude`, and creates an initial local commit with fallback local git identity so worktrees work immediately.
8. **Shared session board (`team_notes`), per-role `owns` & `fresh`, live visual task-flow graph, X-ray spend, and direct file preview.**
   - `team_notes` SQLite table (`ON DELETE CASCADE` on `sessions`), `tofu team note "<text>"` / `tofu team note rm <id>` (`POST/DELETE /internal/team/note`), and user board controls (`POST/DELETE /api/v1/sessions/{s}/notes`) let every role and the user pin contracts, asset paths, and conventions visible in `tofu team` and the `TeamBar`.
   - `Member.owns` (assigned folders/paths) and `Member.fresh` (auto-clear idle worker on each lead `ask`) appear in the editor, `tofu team`, and briefs.
   - `TeamGraph` animates live task packets flowing downward (lead → worker) and returning answers flowing upward (worker → lead) with midpoint task pills and pulsing role rings; `TeamBar` shows total session spend by provider, per-node live turn tokens, and clickable file chips that open directly in Tofu's file/image viewer.

## Consequences
- Existing single-ID `tofu team wait <id>` and `POST /internal/team/ask` calls remain fully backwards-compatible.
- Teams using `Member.worktree` require the project to be a git repository with at least one commit (same as Solo worktrees).
- Handoffs are persisted in SQLite and pruned automatically when their session is deleted.
