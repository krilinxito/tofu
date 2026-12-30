# ADR 0042: Lock-Safe ACP Cancel, Fair Scope Gate & Independent Cron Runs

## Status
Accepted

## Context
A review of the daemon found:
1. An ACP agent can ask for several permissions at once, but only the last was kept: the others waited forever, even after a cancel.
2. `CancelHandoff` sent `Escape` to a pane, which an ACP worker doesn't have, so the worker kept going.
3. `checkBudget` runs with the registry's lock held and called `cancelACP`, which takes it again: the daemon froze when a working ACP agent
   reached its budget.
4. The scope gate (ADR 0033) blamed a role for files it didn't touch: other roles' and the user's changes in a shared checkout, and the user's
   own commits when a worktree was made from a branch other than `main`.
5. A slow cron script held the scheduler, so other crons missed their minute, and missed runs aren't caught up.

## Decision
- **Permissions:** each ACP session keeps its open requests in order, each with its own dialog id. The user answers one at a time; cancel ends all of
  them, and switching to Turbo approves them.
- **Cancel:** `cancelACPLocked` is for callers that hold the registry's lock. It tells the agent in the background, with a timeout.
- **Scope gate:** on a `tofu/*` branch the base is the closest merge-base with what the main checkout is on, `main` or `master`, and files outside
  `owns` still block. In a shared checkout git can't tell who changed a file, so they only warn. Conflict markers block in both.
- **Crons:** each due cron runs on its own. A cron whose last scheduled run is still going skips this one. Runs are still never retried.

## Consequences
- `owns` is only enforced in worktrees. Roles that must stay inside their folders should use one.
- Two crons on the same project can now run at the same time.
