# ADR 0051: OpenCode is managed like Antigravity

- **Status:** accepted
- **Date:** 2026-12-30

## Context
Tofu could start OpenCode and little else: no choice of effort or mode, the header showed its default model instead of the chosen one, tools showed
in the chat without their file or command, and nothing could stop it. The owner asked to choose its model and to have limits, like Antigravity.

Measured with OpenCode 2.3.0 (`opencode acp`) and a free model (`docs/samples/acp/opencode_turn.jsonl`):
- its options are `model`, `mode` (`build`, `plan`) and, for models that have it, `effort`, whose levels differ per model;
- it says what a conversation used and cost **once, at the end of the turn**, and never how much of a plan is left;
- it announces a tool first and says what it is for in a later update;
- it keeps **one MCP server per name and folder**. A second agent in the same folder, with another key in its environment, replaced the first one's
  server: the first lost its call in progress and then acted as the second. With the same command and environment it keeps one server, and each
  call carries the conversation it comes from (`_meta["ai.opencode/sessionID"]`).

## Decision
- **Model, effort and mode** are chosen at the start and changed live, in sessions, teams and schedules. Modes: OpenCode's own rules, plan, and
  bypass, where Tofu answers its permission requests. It has no "accept edits" or "auto".
- **Limits in tokens and dollars** (`stop_tokens`, `stop_usd`), per agent, off by default. They are checked at the end of a turn, so a turn can go
  past them. An agent that reached one takes no messages until it is raised. The percentages of a window don't apply to it.
- **One key for all OpenCode agents** of a daemon, new each time it starts. Their MCP servers are started the same way, without an agent id;
  `tofu mcp` passes on the conversation (`X-Tofu-Conversation`) and the daemon finds its live agent. Calls that carry a conversation run at the same
  time, so an agent in `team_wait` doesn't hold the one it waits for.

## Consequences
- An orchestrator and a helper, both OpenCode in one folder, handed over a task and got the right identity each (22 s with a free model).
- OpenCode agents of one daemon are told apart by the conversation OpenCode reports, not by a secret of their own. They run as the same user, in one
  OpenCode service, so a key each didn't separate them either. Other kinds keep a key per agent.
- A conversation Tofu didn't start, such as an OpenCode subagent's, can't use Tofu's tools.
- Factory's caps for the account don't apply to OpenCode: give its agents a limit of their own.
- Not verified: the cost of a paid model (the ones available were free, so it was always $0), and whether that cost goes on or starts again when a
  conversation is resumed.
