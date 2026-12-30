# ADR 0046: Refresh the quota when Usage opens

- **Status:** accepted
- **Date:** 2026-12-30

## Context
Quota readings came only from working agents. After days without one, every window had been renewed and Usage showed "0 %" with an age of days,
which reads as "nothing used". On the day this was written it said 0 % where Antigravity's week was at 72 %.

## Decision
- Opening Usage, or its Refresh button, has the daemon run `agy usage --json` (`POST /usage/refresh`), at most once a minute. It is agy's own
  command: checked with agy signed in and no agent running, it answered with 0 turns and 0 tokens. It is not polled in the background.
- Claude is not refreshed. Its CLI's help lists no such command; asking Anthropic would need the user's credentials, and a hidden message would
  spend quota and could start a 5-hour window (AGENTS.md, hard rule 1). Usage says where its numbers come from instead.
- The daemon keeps when the provider last said each window (`quota_read`), also when the number didn't change. A window renewed after that is
  `unknown`; the 0 stays as the base for shares and caps, but Usage and `tofu usage` don't show it as a fact.

## Consequences
- An older daemon answers 404 to the refresh; Usage then shows its stored readings as before.
- The limits button of a running agent still counts a renewed window as 0 until the next reading.
