# ADR 0036: Chat-First `@mentions`, Factory Turbo Default, Default `tofu mcp`, Lightweight Roles & UI Stability

- **Status:** Accepted (v0.29.0)
- **Date:** 2026-12-28

## Context

After shipping Agent Relay & Fallback Chains (v0.28.0), real daily usage of Tofu in Co-Pilot and Factory workflows revealed six recurring friction points:

1. **Reader stability & UI layering regressions:** `Reader.svelte` derived `new Conversation(api, session, agent.id, sub?.id)` directly from the full `agent` prop object, causing every SSE `session.updated` event to recreate `Conversation` in `'loading'`, lose scroll & `older()` history, and unmount `<Viewer>` (whose `history.back()` also interfered with hash routes). Meanwhile, `CatLounge` lacked `isolation: isolate`, allowing high internal `z-index` cats to leak over `NewSession` and `Edit team` modals; `BudgetMeter` popovers were clipped by `.strip` (`overflow-x: auto`); Factory Banner text buttons inherited square `.small-btn` dimensions; and `MemoryPanel`'s right drawer truncated `Mailbox`.
2. **Factory Mode permission stalls:** `agy` did not map `bypass` to `--dangerously-skip-permissions`, Factory defaulted to `accept-edits` (causing overnight runs to pause on shell confirmations), and startup `"Do you trust this folder?"` screens blocked newly created `.tofu/worktrees/*` agents until manually clicked.
3. **Manual MCP wiring & Bash quoting friction:** `tofu mcp` was optional and lacked team coordination tools (`team_status`, `team_ask`, `team_wait`, `team_note`), forcing orchestrators to shell out to `tofu team ask` through Git Bash where nested quotes frequently broke.
4. **Verbose system prompts in chat & heavy role briefs:** Inter-agent role briefs, orchestrator setup blocks, relay handoffs, and Factory directives rendered verbatim inside user bubbles, cluttering the chat stream and repeating CLI docs already in the bundled `tofu` skill.
5. **Manual node-graph friction:** Maintaining a separate drag-and-drop node graph (`TeamGraph`) added friction compared to the living **Cat Lounge** and direct chat orchestration.

## Decision

1. **UI Stability & Layering Discipline:**
   - Key `Conversation` via `ConversationSlot` strictly on `(api, session, agentId, subId)` primitives and drive polling from `isEnded` so `idle ↔ working ↔ needs_input` transitions never reset feeds, scroll, or open `<Viewer>` dialogs (which now use `onMount` without mutating `window.history`).
   - Isolate `.lounge` with `isolation: isolate; z-index: 0`, standardize global z-index layers (floating panels `30`, fixed popovers `110`, modals/sheets `120/121`, confirm dialogs `200+`), position `BudgetMeter` / `ContextMeter` popovers with `position: fixed`, add dedicated `.fb-btn` styling for Factory Banner text buttons, and use a `@container (max-width: 310px)` query in `MemoryPanel` so `Memory | Specs | Mailbox` always fit cleanly.
2. **Factory Turbo (Full Auto) Default & Safe Auto-Trust:**
   - Map `mode: "bypass"` (`Turbo (Full Auto)`) to verified native flags: `agy --dangerously-skip-permissions`, `claude --permission-mode 'bypassPermissions'`, and `codex --dangerously-bypass-approvals-and-sandbox` (with `codex` `auto` → `-a never`).
   - Default Factory Mode to **Turbo (`bypass`)** across both Git/worktree and non-Git projects, with a visible inline selector (`Turbo (Full Auto) | Auto | Accept edits`) in Home, NewSession, and the SessionView Factory Banner, plus 1-click **Turbo Relay** for live interactive agents upgraded to Factory.
   - Add a strict startup trust-dialog detector `agent.IsTrustFolderPrompt` (verified against `claude/screen-trust.txt` and `agy/screen-trust.txt`, rejecting all tool/edit/command prompts) gated by `settings.auto_trust_projects` (default `true`), firing at most once per agent start and **only** when `a.Cwd` resolves strictly inside a registered Tofu project root (including `.tofu/worktrees/*`). When disabled, `Question.svelte` offers a 1-click **"Trust & auto-trust my registered Tofu projects"** button.
3. **`tofu mcp` by Default + Complete Orchestra Tools:**
   - Extend `tofu mcp` with 4 compact Orchestra tools (`team_status`, `team_ask`, `team_wait`, `team_note`) keeping total `tools/list` schema under 600 tokens, and respond cleanly to `initialize`/`tools/list` even outside a live Tofu session.
   - Register/remove `tofu mcp` by default during `tofu integrate` (`--no-mcp` to opt out) strictly via each CLI's official command (`claude mcp add --scope user tofu -- <exe> mcp`, `agy mcp add tofu <exe> mcp`, `codex`/`opencode` when installed), never hand-editing MCP config files (`AGENTS.md` rule #5). Expose `GET /api/v1/mcp/status` and `POST /api/v1/mcp/reconnect` with a 1-click **Reconnect MCP** card in Settings, and bump the bundled `tofu` skill to `v4`.
4. **Prompt Folding, `.tofu/roles/` & Optional Native `--agent`:**
   - Add `splitSystemPrompt` (`web/src/lib/promptFold.ts`) to fold role briefs (compact and legacy), orchestrator setups, relay handoffs, and Factory directives into collapsible Hobonichi audit stamps above clean user bubbles in `Reader.svelte`.
   - Slim `roleBrief()` ~75% to a 1–2 line structural header (`[Role: ... | owns: ... | skills: /...]`) + `---\n[Task]`.
   - Add project-local versionable role files `.tofu/roles/<slug>.md` (`daemon/internal/board/roles.go`, `/api/v1/projects/{p}/roles`) with strict slug and symlink/junction validation, linked `skills[]`, and opt-in `native_agent: true` syncing project-local `.claude/agents/tofu-<role>.md`, `.agents/agents/tofu-<role>.md` (`agy`), or `.opencode/agents/tofu-<role>.md` (`permission:` singular) and launching `claude`/`agy` with `--agent tofu-<role>` so instructions survive `/clear` with zero re-injection.
5. **Chat-First `@mentions` & Cat Lounge Direct Editing (No `TeamGraph`):**
   - Remove `TeamGraph.svelte` and the `Lounge | Graph` toggle; Cat Lounge is the sole visual studio, and `TeamEditor` uses an editorial Hobonichi role list.
   - In Cat Lounge, normal click on a cat opens its chat; a quick pencil button and right-click open an inline **Quick Role Editor** drawer (provider, model, effort, permissions, `owns`, `fresh`, `worktree`, linked skills, native `--agent`, fallback chain) plus an `+ Add cat` button.
   - Upgrade `@` completion in `Reader.svelte` and `Home.svelte` with **Agents & Roles** (live agents, `.tofu/roles/`, presets, and shortcuts `@opus`, `@sonnet`, `@neon`, `@carbon`, `@codex`) above **Project files**: leading `@handle` in chat routes or spawns that agent in parallel (with desktop Split View); multiple `@mentions` on Home preview the cats live in the Lounge and launch an Auto-Squad on Enter.

## Consequences

- Zero harness violations: Tofu still runs unmodified CLIs, never touches agent credentials, and registers MCP exclusively via official CLI commands.
- Long-running chat sessions stay completely stable across high-frequency SSE updates, Factory runs no longer stall on permission or worktree trust prompts, and multi-agent orchestration becomes a natural chat-first flow.
