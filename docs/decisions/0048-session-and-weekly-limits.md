# ADR 0048: Limits per session and for the account's week

- **Status:** accepted
- **Date:** 2026-12-30

## Context
Limits were per agent (its share of 5 hours and of the week) plus a cap on the account's 5 hours. A team of five agents at 30 % each could use
the whole window without reaching any of them, and nothing stopped work when the week was nearly gone. The panel didn't say which limit would
come first, nor which one had stopped an agent.

## Decision
- **Session limit** (`session_stop_pct`): the shares of all the session's agents, ended ones included, added up **per subscription**. Percentages
  of Claude's and Antigravity's windows are of different things, so they are never added together. Reaching it stops the agents of that
  subscription.
- **Weekly cap** (`account_week_stop_pct`): stops agents once the account used that much of its week, whoever used it. Set per session, with a
  default per device (`[budget]`, Settings). Off by default: it would stop people who are used to finishing their week.
- Both live in `sessions.limits` (JSON) and change with `PATCH /sessions/{s}` `{limits}`. The limits per agent stay as they were.
- A refused message and the banner name the limit that was reached, and the button raises that one.
- The panel shows the account's two windows with a mark where work stops, who used them, the limits grouped by what they count (this agent,
  this session, the whole account), and the one that comes next. Empty means off.
- **Cold start:** Claude tells its use right after an agent's first answer. When nobody in Tofu had worked for 5 minutes, that reading also
  holds what was used elsewhere since; the first agent got all of it (3 points in a test, for one answer). Such a reading, within a minute of
  the work starting, now counts at most 1 point as the agent's. The rest is "outside Tofu or unknown".

## Consequences
- Tried with real agents: a session limit stopped its three agents, a weekly cap below what was used stopped them at once, and raising either
  let them go on.
- Shares are still estimates. The cold-start rule may undercount a heavy first answer; the next readings count whole.
- Not applied to Antigravity, which reports at the end of a turn, when the work can be large.
