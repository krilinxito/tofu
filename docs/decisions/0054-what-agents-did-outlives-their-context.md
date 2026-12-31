# ADR 0054: What agents did outlives their context

- **Status:** accepted
- **Date:** 2026-12-31

## Context
"Fresh context per task" clears a worker before each task. A task is what a lead hands out with `tofu team ask`, never something Tofu guesses. It
had two holes:
- The role was sent again only on that path. After a `/clear` by the user or the lead, the next message reached an agent that didn't know who it
  was. The orchestrator never got its role back.
- The chat follows the agent's current conversation, so clearing it hid everything before. The team panel showed the last six tasks, without what
  was answered, and "done" only meant that the turn had ended.

Other orchestrators keep one conversation per task, tell finished from verified, watch for agents that stop moving and queue their merges.

## Decision
- **Identity.** An agent whose context was cleared is owed its role. The next message typed into it carries the role's brief first, the same visible
  text a new agent gets. For the orchestrator Tofu builds it from the team and its goal. Nothing is injected through hooks (rule 1, rule 2).
- **Record.** A task keeps the conversation it was done in, its answer (clipped), files, time and tokens, taken once when it is done. The
  conversations of each agent are listed in `conversations`. Transcripts stay where the agent writes them; Tofu only points to them, and opens one
  only by an id it recorded for that agent.
- **Done panel.** Per agent or for the whole team, also in ended sessions: tasks, state, answer, files, and the old conversation, read only.
- **Continue.** `tofu team ask --continue` keeps the context even for a role marked fresh: for corrections of what it just did. Not with `--fresh`.
- **Done is not checked.** `verified` is apart from the state: unset, `passed` or `failed`, with who checked. It comes from the project's checks
  (`.tofu/checks/`), run by the user, by the lead (`tofu team verify`), by finishing a task card or before a merge. Never from what an agent says.
- **May be stuck.** An agent working for 10 minutes without any sign of progress (30 with a command running) has `quiet_since`. Waiting for the
  team, subagents at work and the computer sleeping don't count. It is told, once; Tofu never stops or restarts it. A role that fails twice in a row
  is pointed out in the team panel.
- **Merge queue.** One merge at a time per project. The branch first takes in main in its own worktree, the checks run on both together, and only
  that result goes into main. If main moved meanwhile it starts over, up to three times. A conflict or a failed check leaves main alone. It refuses
  while an agent works in that worktree and main has moved. `--skip-checks`, or "Merge anyway", skips the checks, not the queue.

## Consequences
- Taking in main adds a merge commit to the worker's branch when main has moved.
- Tasks finished before this have no stored answer or conversation.
- A `/clear` typed in the terminal within a minute of the role being sent isn't noticed as a new loss.
- The queue lives in memory: a daemon restart drops who was waiting, and they ask again.
- If the agent's own transcript is deleted, the record stays and the conversation can't be read.
