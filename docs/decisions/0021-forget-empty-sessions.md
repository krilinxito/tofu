# 0021: Sessions in which nothing happened are not kept

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

A session that was created and ended without anyone talking to its agents stayed in history like any other. It had nothing to read, and
**Resume** failed: Claude reports its conversation id and transcript path in `SessionStart`, before it writes the file with the first
message, so the agent looked resumable while `claude --resume <id>` found no conversation. History filled up with such sessions.

## Decision

- **When a session ends and none of its agents had a conversation, Tofu deletes it** instead of keeping it as ended. Only Tofu's rows go
  (as with Delete from history); agents are stopped exactly as before, and their own files are never touched.
- **"Had a conversation"** (`session/forget.go`): tokens were counted for it, or its transcript holds at least one item. A transcript that is
  reported but missing, or that has no items, counts as none; so does an agent that never reported one (a shell never does). If the
  transcript can't be read for another reason (outside the folders Tofu may read, an I/O error), the session is kept: losing history by
  mistake is worse than keeping an empty one.
- **When:** at once when the user ends it (End, stopping its last agent) or when its agent fails to start (`POST /sessions` then answers with
  the error instead of `201` with a `warning`). A session whose agents exited by themselves, or that Reconcile no longer finds, is forgotten
  one minute later, in Reconcile: the multiplexer may fail to list an agent for a moment, and Reconcile revives agents that come back
  (ADR 0002). The wait lives in memory; with the hourly pruning (and at start) the daemon also forgets every ended session that is empty and
  ended over a minute ago, which covers waits lost to a restart and the sessions that ended empty before this rule.
- Clients learn of it from `session.deleted`. A session view whose session disappears goes back home and says why.

## Alternatives

- **Hide empty sessions in the client:** they would still fill the database and the CLI's `tofu ls -a`, and every client would repeat the rule.
- **Check `resumable` only (conversation id + transcript path):** that is exactly what Claude reports before any message, the case to fix.
- **Delete at once in every case:** simpler, but a moment's multiplexer hiccup would delete the session of an agent that is still running,
  which then shows as an untracked pane.
- **Only a periodic sweep of history:** simpler, but an empty session would linger for up to an hour after the user ended it. The sweep runs
  hourly as a backstop; reading the end of each transcript once an hour is cheap.
