# ADR 0047: Factory runs without anyone there

- **Status:** accepted; its rule on Tofu's own MCP tools is widened by ADR 0050
- **Date:** 2026-12-30

## Context
Factory was tried with real agents for the first time (Claude Haiku and Gemini Helium, two small tasks each). The simulated tests passed; the
real runs did not finish alone:

1. `tofu` was not on the agents' PATH: the installer doesn't add it. Claude then edited cards by hand and skipped the gate.
2. Antigravity's agents share one process, so its shell has no agent identity and `tofu tasks` refused to work there.
3. In mode `auto`, Antigravity asked permission for each of Tofu's own MCP tools, with nobody there to answer.
4. An orchestrator marked a task done before merging the worker's branch. The check passed on a checkout without the code.
5. A solo run finished with nothing committed.
6. Of nine Claude starts in new folders, four were lost. One answered "No, exit" to the trust dialog. Three were still running, but Tofu had
   ended them: `Reconcile` compared a list of panes read before they started with agents stored after it.

## Decision
- The daemon puts its own folder first on its PATH, so agents inherit it. The user's PATH is not changed.
- `tofu tasks`, `mem`, `spec` and `team` name the MCP tools to use when they can't tell which agent called. Factory's first message names those
  tools first. A new tool, `task_block`, covers what only the CLI could do.
- **In a Factory session only**, Tofu allows its own MCP tools by itself, once per request: the server must be `tofu` or `tofu_<8 hex>`, and the
  tool must be on a list. `task_done`, `project_check` and `team_ask` run commands or hand out work, so they also need mode `auto`.
  `team_compose` and `team_role` always ask. The user opted in by starting Factory (AGENTS.md, hard rule 2).
- Claiming a task stores the checkout's commit in the card (`base`). `done` is refused if nothing changed there since, and names the `tofu/*`
  branches not merged yet. `--no-changes` (MCP `no_changes`) is for tasks that need no file changes.
- In Factory, `done` is refused in a `tofu/*` worktree with uncommitted changes. The user's own checkout is left alone.
- Neither refusal counts as a failed attempt.
- The trust dialog is confirmed only after the cursor stayed on "Yes" for 0.6 s; if it moves back, it is moved again.
- `Reconcile` doesn't end an agent that started after the panes were read.

## Consequences
- The same runs, repeated: 2 of 2 tasks solo and 2 of 2 as a team, committed, with no approval by hand; nine of nine Claude starts survived.
- That the dialog is drawn twice is inferred from the screens seen, not from Claude's code.
- "Nothing changed" is per checkout: any change since the claim, also another agent's, satisfies it. It catches an empty check, not a wrong one.
- On Linux and macOS, a tmux server that is already running keeps its old PATH until it restarts. On Windows, psmux took the new one at once.
