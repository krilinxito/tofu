# ADR 0040: Chat-First New Session, Natural-Language Orchestra & Honest CLI Onboarding

## Status
Accepted (v0.32.0)

## Context
Two friction points hurt first-time and daily use of Tofu:
1. **Dishonest CLI advertising & terminal onboarding:** `daemon/cmd/tofu/daemon.go` placed every enabled agent (`claude`, `agy`, `opencode`, `codex`, `shell`) into `DeviceInfo.Agents` regardless of whether its binary was installed. Users with only Claude Code saw `@neon`, Antigravity, Codex, OpenCode, and multi-model squads that could not run, and new users had to drop to a terminal to run `tofu integrate`.
2. **Configuration wall before the first prompt:** Clicking `+` (`NewSession.svelte`) presented a multi-section form (`Runs on → Project → Solo vs Orchestra → TeamEditor → Factory → Goal → Title`), and turning a Solo chat into an Orchestra required picking a saved blueprint up front rather than describing the team in plain language.

## Decision

### 1. Real Installed-CLI Detection, Health Checks & 1-Click Onboarding
- Added `daemon/internal/integrate/cli_status.go` (`CLIProbe`, `ResolveCLI`, `CheckHooks`, `ParseSemver`, `CheckOutdated`).
- `DeviceInfo.Agents` and `Registry` commands now include **only** enabled agents whose binary is actually installed (`exec.LookPath` + `ext.Find` + explicit `config.toml` override; `shell` always available when enabled), backed by a lightweight cached probe refreshed on demand.
- Added `GET /api/v1/cli/status` (installed state, binary path, cached `--version`, `hooks_connected`, `mcp_connected`, `outdated_warning` + copyable `update_hint`) and `POST /api/v1/cli/connect` (runs observe-only `Integrator.Apply` + official CLI `EnsureMCP` + `EnsureDefaultSkills` in 1 click).
- Added a quiet `CliBanner.svelte` in Home (auto-hidden once connected and up to date) and Settings (`showAll`), and strictly filtered `@mentions`, presets, and blueprints to installed CLIs.

### 2. Agent Self-Awareness & Natural-Language Team Composition (`tofu mcp`)
- Preserves AGENTS.md Rule #1 (**window, not a harness — zero hidden proxy LLM calls**): the user's own agent interprets natural language and calls structured local MCP tools.
- Added `GET /internal/workspace` and MCP tool `workspace_info` (working in both Solo and Orchestra sessions) returning ground truth: `mode`, `project`, `device`, `is_git`, `self`, `installed_agents` (with available models), local `skills`, `.tofu/roles/`, and an explicit grounding note stating that other providers are separate agents launched via `team_compose` only when installed.
- Added `POST /internal/team/compose`, `Registry.ComposeTeam`, and MCP tool `team_compose` allowing a Solo agent (or an existing orchestrator adding roles mid-session) to propose custom roles with installed `kind`, `model`, `effort`, `owns`, `worktree`, `skills`, `fresh`, `max_review_loops`, and free-form natural-language `instructions` (soft skills, rigor, style).
- Daemon strictly refuses uninstalled local `kind`s with a helpful list of installed CLIs, sanitizes role slugs, builds role briefs (`Owns` + `Skills` + `Context`), and reuses `TeamRequest` / `ApproveTeamStart` so the user gets 1-click confirmation (or auto-start if opted in).
- Updated bundled `tofu` skill to `v7`.

### 3. Chat-First New Session, Unified Home Composer & In-Chat Proposal Card
- Added `POST /api/v1/projects/{p}/attachments` (strictly inside `.tofu/attachments/` of registered project roots) so users can attach images, audio, and files from the very first prompt in both `NewSession.svelte` and `Home.svelte`.
- Redesigned `NewSession.svelte` (`+` / `Ctrl+N`) into a calm chat-first modal: compact single top row (Project + New project, Device only if >1, installed Agent & Model popover, Night/Factory toggle), hero textarea with attachments and installed-only `@mentions`, single primary Start button (`Enter` submits, `Shift+Enter` newline), and a discreet collapsed "Advanced" disclosure for saved blueprints, manual `TeamEditor`, and Sleep Safe Factory caps. Removed `Solo vs Orchestra` fork, `Plan first` checkbox, and `Goal`/`Title` form clutter from the default surface.
- Aligned `Home.svelte` to the same model (removed `Plan first`, hid multi-model squads/blueprints requiring uninstalled CLIs, added pre-session attachments).
- Added `TeamProposalCard.svelte` rendered directly inside `SessionView.svelte` (and reused in `Inbox.svelte`) showing the proposed reason, roles (`AgentIcon`, role, model, skills, 1-line focus), and **Approve & start** / **Always auto-start** / **Decline** actions.

## Consequences
- First-time users with a single installed CLI see only what actually works on their machine and connect hooks + MCP in one click.
- Starting any task is a single chat prompt; planning and multi-agent team composition happen naturally in conversation with explicit user approval.
- Zero new runtime dependencies, zero proxy LLM calls, zero changes to agent credential boundaries.
