# 0022: Archived projects

Date: 2026-12-15. Status: accepted.

## Context
Projects pile up: a folder tried once, Scratch for someone who never uses it. Removing one unregisters it and drops its session
history, and builtin and config projects can't be removed at all.

## Decision
- A project can be archived (`PATCH /projects/{p}` `{archived}`), whatever its source, Scratch included. It is a flag in the
  `projects` row (`archived`), kept across restarts; config import leaves it alone.
- Archived projects fold under "Archived · N" in Projects, are left out of New session (unless it was opened from that project),
  and their history leaves the sidebar. Running sessions always show.
- Nothing is deleted: not the folder, not the sessions. Starting a session in an archived project brings it back.

## Consequences
- Putting a project away is cheap and undoable, so removing stays for projects the user really wants gone.
- One more column; old daemons ignore it.
