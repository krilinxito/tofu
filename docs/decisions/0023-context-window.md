# 0023: Context window per agent and subagent

Date: 2026-12-15. Status: accepted.

## Context
With several subagents in one chat, the user wants to see how full each one's context is. Tofu already reads every call's tokens
from the transcripts (§18), the agent's and each subagent's, and keeps the last call per owner. The statusline reports the
window size, but only for the agent; Claude's `SubagentStop` also carries one, but only when the subagent is done.

## Decision
- Used = the last call's input + cache read + cache write, from the usage rows Tofu already has. No new reads, no new table.
- Size = the statusline's `context_window.context_window_size`, kept in memory per agent. Until it reports, and for subagents
  (which may run on another model), it is the agent's reported size or its usual one (Claude 200k, agy 1M), marked `guessed`;
  if a call held more than that, the model must be a long-context one and the size is at least 1M.
- The API adds `context: {used, size, guessed?}` to agents and subagents; nothing is stored.

## Consequences
- A guessed size can be wrong for a subagent on another model; the UI marks it with `~`.
- After a daemon restart, sizes are guesses until each agent's next statusline.
