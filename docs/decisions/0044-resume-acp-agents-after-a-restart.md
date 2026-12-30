# ADR 0044: ACP Agents Go On After the Daemon Restarts

## Status
Accepted. Completes ADR 0037.

## Context
Agents in a terminal belong to the multiplexer and survive the daemon. ACP agents (Antigravity, OpenCode, Codex) run in processes that talk to
the daemon over stdio, so they end with it. After an update or restart they were marked as ended and the user had to resume each one. While
stopping, a cut turn could also mark its agent as failed and start a relay to another provider.

## Decision
- **At start,** the ACP agents that were running when the last daemon stopped are resumed in the background, with the same conversation, mode and
  limits, as the Resume button does. Agents the user ended stay ended. It is tried once: one that can't be resumed keeps its Resume button.
- **Nothing is sent to them** (DESIGN §20). If a turn was cut short, the conversation says so and the agent is marked for attention.
- **While stopping,** what a dying ACP process reports changes nothing in the store.
- **The port is taken first.** A second daemon used to mark the first one's ACP agents as ended before noticing that the port was in use.

Not chosen: a separate process that owns the ACP agents and outlives the daemon. It would also save the turn in progress, but it is another
long-lived program to update, secure and reconnect to.

## Consequences
- The turn in progress, open permission requests and messages waiting behind that turn are lost.
- Team handoffs an ACP agent was working on end as `ended`; the lead has to send them again.
- For some seconds after a restart these agents show as ended.
