# ADR 0052: Codex is managed like the others

- **Status:** accepted
- **Date:** 2026-12-30

## Context
Codex had a chat over `codex app-server` (ADR 0037), but choosing a model did nothing (Tofu called a method that doesn't exist), its agents had no
Tofu tools, every kind of request got the same answer, a failed turn looked like a finished one, and nothing said what it used.

Measured with Codex CLI 0.180.0, a free ChatGPT plan and its smallest model (`docs/samples/acp/codex_turn.jsonl`):
- the model, effort, approval policy, approval reviewer and sandbox go **with each turn** and hold for the next ones;
- a thread takes its own MCP servers in `thread/start` (`config.mcp_servers`): two threads in one folder each kept theirs;
- it says the tokens of **each call to the model** and, right after, how much of the account is used, with **how long the window lasts**. The free
  plan has a single window of a day; paid ones are expected to have 5 hours and a week;
- on Windows, without Codex's own sandbox set up, asking for `workspace-write` gives read-only: it then asks before each change;
- `auto_review` has a reviewer of Codex's answer instead of the user.

## Decision
- **Model and effort** come from Codex's `model/list`, which depends on the account. An effort the model doesn't take is not sent.
- **Permissions:** nothing chosen = as the user configured Codex. *Asks first* = `on-request`, answered by the user. *Auto* = `on-request`, answered
  by Codex's reviewer. *Plan* = read-only sandbox. *Turbo* = no sandbox, never asks. Tofu doesn't set up Codex's Windows sandbox or change its
  configuration: that is the user's choice.
- **Tofu's tools** go to each thread with its agent's own key. The ones that never ask (ADR 0050) are marked so in the thread's configuration, and
  they may take up to an hour (`team_wait`), not Codex's usual minute.
- **Requests** are answered in the form each takes. Those Tofu doesn't know are refused, among them the ones for sign-in tokens (rule 1). A subagent's
  requests go to its agent's user. A form of an MCP server is declined: there is nowhere to fill it in.
- **Quota:** pool `codex`. A window of up to a day takes the place of the 5 hours, a longer one that of the week, and its real length is kept
  (`quota_read.minutes`) and shown by its name. All limits in % work, and since Codex reports during a turn, they also stop a long one.
  `POST /usage/refresh` asks Codex too (`account/rateLimits/read`): it sends no message. With no Codex running, one is started just for that.
- Ending an agent no longer archives its conversation; archived ones are taken out of the archive when resumed.

## Consequences
- With an API key instead of a plan there is no quota: the panel shows tokens and takes a limit in tokens, as before.
- In *Auto* without Codex's sandbox, the reviewer looks at every change, which uses some more of the plan. Its tokens count as "outside Tofu".
- Factory's caps for the account are only for Claude and Antigravity: give Codex agents a limit of their own.
- Not verified: a paid plan's windows (only a free one was available) and `codex-acp`, which is still used when it is installed.
