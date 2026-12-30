# ADR 0049: What Co-Pilot needed with real agents

- **Status:** accepted
- **Date:** 2026-12-30

## Context
Co-Pilot was tried with Claude Haiku and Gemini Helium, once with each as the orchestrator: a spec with an open question, a worker that had to
ask instead of guess, a review, a check in `.tofu/checks/` that the first version broke, and a merge. Messages, specs and checks worked, and the
check did stop the merge. What went wrong on the way:

1. A worker's `git commit` failed on `index.lock`. Tofu looks at worktrees with `git status` and `git diff`, which rewrite the index. In a test
   with three such readers, 21 of 67 commits hit the lock; without optional locks, none of 65.
2. Antigravity's agents had no way to write a spec, see a worker's diff or merge: those were only in the CLI, which can't tell which agent
   calls it (ADR 0047). One wrote the spec by hand with a status Tofu doesn't know.
3. `team_msg` called with `text` instead of `body` read the inbox and said nothing was wrong: the answer was lost.
4. Saving a spec without a status set it back to draft, and writing back what `tofu spec get` prints doubled its heading.
5. `team_wait` ended as soon as a worker asked the user anything, also for a permission answered in two seconds. The orchestrator then ended
   its turn and left the work unmerged.
6. `team ask --worktree` said every coder was busy when the coder was free in another worktree.

## Decision
- Tofu runs git with `GIT_OPTIONAL_LOCKS=0` (`internal/gitenv`).
- New MCP tools: `spec_write`, `team_diff`, `team_merge`. `team_merge` runs the checks and can't skip them. In Factory they follow ADR 0047:
  allowed without asking, `team_merge` only in mode `auto`.
- `team_msg` takes `text` too, and `to` without a text is an error.
- An agent's save keeps what it leaves out, so `--status done` alone closes a spec. A printed or file header is not part of the body.
- `team_wait` goes on for a minute while a worker has a question for the user, then says to wait again.
- `team ask` says in which worktree the free agent is.

## Consequences
- The second run ended with the work merged, the tests passing and the spec done.
- The list of MCP tools grew by about 180 tokens.
- In Co-Pilot, Antigravity still asks for each of Tofu's own tools: 18 times in the second run. Allowing the harmless ones is the user's decision.
