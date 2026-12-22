# 0031: Relaxed Co-Pilot/Factory rules, Claude permission modes, and Sprint 1 fluidity

## Status
Accepted (DESIGN v0.27). Amends ADR 0024, ADR 0025, ADR 0028, and ADR 0029.

## Context
Daily real-world usage on two \$20/month subscriptions (Claude Pro + Antigravity Pro) exposed four self-imposed constraints that hindered fluidity and overnight workflows without protecting against any actual provider ToS or ban risk:
1. **No permission modes on Claude Code.** `agy` supported `--mode` (`accept-edits`, `auto`, `plan`), while Claude Code was refused `mode` even though `claude --permission-mode <acceptEdits|auto|plan|bypassPermissions>` is an official CLI flag.
2. **Rigid prohibition on user-initiated queuing/delivery.** Tofu's wording blocked user-authored message queues, asynchronous mailbox delivery, and opt-in Factory task progression — even though all of them run the official unmodified interactive CLIs within the user's normal subscription limits.
3. **Hooks locked strictly to observe-only forever.** Both Claude Code and Antigravity officially document decision hooks (e.g., `Stop` / `PreToolUse`). Keeping hooks observe-only by default in Co-Pilot is still right, while allowing explicit opt-in guardrails (verification gates, subagent budget stops) in Factory mode carries zero ban risk.
4. **Heavy shell-only agent coordination and redundant first-turn briefs.** `team.ts` injected ~40 lines of `tofu team` command documentation into every orchestrator/lead's first message even after ADR 0030 installed the default `tofu` skill (`SKILL.md`). Furthermore, `tofu team wait` defaulted to 8,000-character replies, inflating token burn on \$20 plans.

## Decision
1. **Keep the real compliance red lines intact:**
   - Still strictly forbidden: reading/copying/proxying credentials or OAuth tokens (`~/.claude/.credentials*`, `~/.gemini/**`), calling Anthropic/Google APIs directly, modifying the official binaries, using an agent as a raw model proxy, or depending on `claude -p` / Claude Agent SDK / `agy -p` in core flows.
2. **Allow explicit, user-opted-in automation & official extension points:**
   - **Claude permission modes:** Support `mode` (`accept-edits` → `--permission-mode acceptEdits`, `auto` → `--permission-mode auto`, `plan` → `--permission-mode plan`, `bypass` → `--permission-mode bypassPermissions`) on `claude` alongside `agy` (`accept-edits`, `auto`, `plan`). `bypass` is intended for isolated git worktrees / Factory mode.
   - **User-authored queues & opt-in workflows:** Tofu may deliver queued user messages when an agent becomes idle, relay messages/tasks in Squad/Factory modes explicitly activated by the user (with 5-hour quota caps), and expose an official local `tofu mcp` stdio server.
   - **Opt-in Factory hooks & Provider Failover (Option A):** Hooks remain observe-only by default; explicit opt-in verification/budget guardrails are permitted when enabled by the user. In multi-provider Factory sessions, when one provider reaches its 5h Sleep Safe cap (`stopped`), Tofu posts a single Mailbox broadcast (`From: "tofu"`) and sends a one-time continuation prompt to idle sibling roles on *other* providers so independent tasks keep progressing via `tofu tasks ready` + `tofu mem`. Once the 5h window resets (`resetWindow`), Tofu unlocks the agent and logs a `"Quota reset"` notice so the **Morning Report** offers a 1-click user-initiated **`Resume <role>`** button — Tofu never runs unattended 24/7 quota-reset loops.
3. **Sprint 1 fluidity & \$20+\$20 token savings:**
   - **Brief diet:** Trim redundant `tofu team` CLI reference from `web/src/lib/team.ts` (delegating command syntax to the bundled `tofu` skill) and add a \$20+\$20-friendly `Design (Claude) + Code (Neon)` preset using `sonnet` + `gemini-4-neon-medium`. Lower default `tofu team wait` reply clip from 8,000 to 2,500 characters (`--full` unchanged).
   - **Prompt-first Home composer & Quick Squads:** Start Solo or 1-click Quick Squad sessions directly from Home with optional worktree isolation (`CreateOpts.Worktree`).
   - **Composer power-ups:** Per-agent **Message Queue** (queue/edit/remove messages while working, auto-sent on idle), `Alt+Up` to edit last message, and 1-click **Plan** button.
   - **Desktop Split View & 1-click handoff:** View 2 agents side-by-side in `SessionView` with a draggable resizer, and forward any assistant message directly to another live agent in the same session with 1 click.

## Consequences
- Zero additional compliance or account-ban risk: all execution stays inside the unmodified interactive official CLIs using official flags, skills, hooks, and MCP.
- First-turn team brief size drops by >60%, and Co-Pilot Squads (e.g., Claude Design + Neon Code) become effortless to run side-by-side.
