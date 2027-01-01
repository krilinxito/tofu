# ADR 0055: Inline diff review comments and per-turn git checkpoints

- **Status:** accepted
- **Date:** 2027-01-01

## Context
Two high-impact capabilities from competing local agent orchestrators (Orca and T3 Code) were missing from Tofu's Co-Pilot and review loop:
- **Inline diff review:** `DiffViewer` lived only inside the Projects view and was read-only. Reviewing an agent's diff required manually copying file paths and line numbers back into chat.
- **Per-turn workspace rewind:** "Stop & edit" could pull a prompt back into the composer, but rolling back the files an agent had already modified or created during earlier turns required manual git commands.

Both must fit Tofu's rules (AGENTS.md): no harness or hidden transcript mutation, strict project-root path isolation, `GIT_OPTIONAL_LOCKS=0`, and Windows-first safety (never touching `.env`, `node_modules`, or `.tofu/`).

## Decision
- **Inline diff review (`DiffViewer` + Session `Diff` panel):**
  - `DiffViewer` parses unified diffs into per-file old and new line numbers (`web/src/lib/diffReview.ts`) and adds a line-number gutter with inline single-line and Shift+click range comments.
  - Comments stay grouped by worktree scope and format into a concise, human-authored review prompt (`file:line` + code quote + feedback) sent only when the user clicks **Send to `<Agent>`** (or **Copy review** when no live agent is attached).
  - `SessionView` gains a dedicated **Diff** side panel (also opened by Factory's **Review & Merge** button), pre-selected to the active agent's worktree.
- **Per-turn git checkpoints (`project/checkpoint.go`, `store/checkpoints.go`, `session/checkpoints.go`, `api/checkpoints.go`):**
  - Before submitting any non-slash prompt to a coding agent in a git project (and right before executing queued ACP turns), Tofu captures a hidden git snapshot using a throwaway `GIT_INDEX_FILE` (`git add -A -- . :(exclude).tofu/worktrees :(exclude).tofu/attachments`, `git write-tree`, `git commit-tree`) pinned under `refs/tofu/checkpoints/<id>`. Real `.git/index`, `HEAD`, branches, tags, and stash are never modified.
  - Restoring (`POST /api/v1/sessions/{s}/agents/{a}/checkpoints/{id}/restore`) refuses while any live coding agent is active in that folder, first captures an automatic `backup` checkpoint so every rewind is undoable, and surgically restores or removes only paths that differ between the current tree and the saved tree. Ignored files (`.env`, `node_modules`) and git commit history are untouched.
  - Conversation rewind stays honest to unmodified CLIs (rule 1): the **Rewind** dialog shows a live diff preview (`GET .../checkpoints/{id}/diff`) and lets the user optionally put the turn's message back in the composer and/or run `/clear` (keeping earlier chat readable in **Done** and re-injecting team roles via ADR 0054).
  - Checkpoints are capped at 50 per agent, backfilled with the agent's conversation id once hooks report it, and their hidden git refs are deleted when pruned or when a session is deleted.

## Consequences
- Checkpoints require a git repository; non-git folders skip turn capture silently without affecting messaging.
- Restoring files leaves `HEAD` unchanged: if an agent committed during a later turn, the commit remains in git history while the working tree reflects the earlier checkpoint (never rewriting pushed history).
- Rewind works from user messages in `Reader` (with a 1-click **Undo** bar immediately after restoring) and from the **Checkpoints** panel in the session menu (including manual checkpoints).
