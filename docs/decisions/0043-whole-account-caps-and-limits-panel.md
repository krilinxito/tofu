# ADR 0043: Whole-Account Caps, Mid-Turn Quota Readings & a Limits Panel That Says What Is Left

## Status
Accepted. Changes how the Factory caps of ADR 0031 work and replaces the limits popover of ADR 0041 §4.

## Context
1. The Factory caps (`Claude ≤ 65 %`) were copied to each agent as a limit on its own share. Three agents at 32 % each left the account at 96 %
   and none stopped. Work outside Tofu didn't count at all.
2. ACP Antigravity agents don't report the account's windows. `agy usage --json` was read only after a turn, and a reading asked for within 60 s
   of the last was dropped, so a long turn could go past any cap.
3. ACP turns report their tokens when they end, so a rise during a long turn was charged to whoever finished first.
4. An agent resumed after its window was renewed kept its share of the old window, and could stop for it.
5. Codex and OpenCode report no quota, but the popover showed them Antigravity's windows and took limits that never acted.

## Decision
- **`account_stop_pct`** stops an agent once the whole account used that much of the 5-hour window, whoever used it. By default it is the
  session's Factory cap for that provider; it can be set per agent, and setting the Factory cap again clears that. With a Factory cap, the default
  per-agent stop doesn't apply (one set by hand does). It is checked at every new reading of the account.
- **Readings:** one is taken when an Antigravity turn starts, every 60 s while one goes on, and after it ends. One asked for too early is put off.
- **Open turns** count by how long they worked, not counting time spent waiting for the user, at the speed ended turns showed. When the
  turn reports its tokens, only the difference counts.
- **Resuming** clears shares of windows that have been renewed.
- **Panel:** what is left of the account, who used it (this agent, Tofu's others, outside Tofu or unknown), and when this agent stops. The toolbar
  button shows what is left. Codex and OpenCode say that they have no quota data.

## Consequences
- A Factory session can stop because of work done elsewhere on the same account. That is the point: the cap keeps the rest for the user.
- Shares are still estimates, more so during open Antigravity turns.
- A reading can be up to 60 s old, so a cap can be passed by what is used in that time.
- An agent started when the account is already past its cap stops at its first measurement, not before it starts.
