# 0012: Budgets in % of the subscription window, per task

- **Status:** Accepted (Phase 8)
- **Date:** 2026-12-14

## Context

The spec planned limits in dollars (`cost.total_cost_usd`). The user is on subscriptions, not the API: what runs out is the account's 5-hour window
and its week, and that is what they want to share between tasks, so that work run in parallel doesn't use it all and leave every task half done.
agy reports no cost at all, only tokens and quota buckets. Neither agent says how much of a window one session used: the window belongs to the
account, and several agents use it at once.

## Decision

- **Unit:** % of the account's 5-hour window (and of the week, shown). Pools: `claude`, `agy-gemini`, `agy-3p`.
- **Share per agent, an estimate:** tokens are read from each agent's and subagent's transcript. Each rise of a window is split among the agents of
  that pool that worked since the previous reading, weighted by tokens (input + 1.25 × cache write + 0.1 × cache read + 5 × output, close to
  how prices weigh them). Alone, an agent's share is exact. The UI and `tofu usage` say "≈" and explain the estimate.
- **Budget per task:** warn at, stop at (defaults 15 % and 30 %), changed live. At the stop, Tofu sends Escape once, shows `over_limit` and refuses
  input from Tofu until the budget is raised. The terminal stays usable.
- **Subagents only warn.** Stopping one subagent would need a hook whose output changes the agent's decisions, which AGENTS.md rule 2 forbids.
  For work that must be stoppable piece by piece, "Add agent" runs a task as its own agent, with its own worktree and budget.
- **Worktrees** live in `<root>/.tofu/worktrees/<name>` on branch `tofu/<name>`, added to `.git/info/exclude` (not `.gitignore`, which Tofu
  doesn't own). Removing one is refused while an agent works there.
- **`tofu usage`** lets an agent see what is left and what similar tasks cost, when the user asks it to run it. Read-only, on a loopback
  endpoint that needs the agent's id; nothing is added to the agent's prompt.
- `usage_samples` replaced by `usage` (per agent and subagent: transcript position, tokens, shares). `agy usage --json` isn't polled: the
  statusline already carries the same buckets.

## Consequences

- Shares are approximate when agents overlap, and a window that rises while no Tofu agent worked (the user in claude.ai) is given to nobody.
- Claude reports `used_percentage` as an integer, so a share moves in steps of 1 % split among the agents working.
- Nothing calls a model API or reads credentials: the numbers come from the statusline and the transcripts Tofu already read.
