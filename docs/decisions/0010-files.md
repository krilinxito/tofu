# 0010: Files are watched by looking, linked by address, and saved only over the version that was read

- **Status:** Accepted (Phase 6; the user agreed to replace fsnotify from the first spec)
- **Date:** 2026-12-14

## Context

Phase 6 shows and edits the files that agents are changing at the same time, from several devices. The first spec said: fsnotify on the project
roots, viewers by type, and an editor that saves with an ETag. While building it:

- On Windows a watched folder stays open. While it is, its parents can't be renamed or deleted, so Tofu would break `git worktree remove`, branch
  switches and an agent's `rm -rf`. fsnotify isn't recursive either: a project means thousands of watches, nearly all for files nobody looks at.
- `<audio>`, `<video>` and downloads can't send the bearer token, and reading a whole video into memory first isn't an option on a phone.
- A masked secret file can't be edited as text: saving the mask would destroy the values.

## Decision

- **Watching.** The client says over `/events` which folders and files are on screen (`{"type":"watch","project","paths"}`, at most 100; the last
  one counts). The daemon looks at just those once a second, opening nothing for longer than a read, and tells only that client
  (`file.changed {project, path}`). Nobody looking, no work. After a reconnect or a wake-up the client reads what it shows again.
- **Links.** `POST …/file/link` gives an address for one file that works without the token: 128+ random bits, in memory only, dropped an hour after
  its last use, when the token is rotated and when the daemon restarts. The path is checked again on every use, the owner check (S3) still applies,
  and secret files never get one.
- **Saving.** The ETag is a hash of the content. `PUT` needs it in `If-Match`, so a save can't undo what an agent did in between (409). The new
  content is written beside the file and swapped in: a crash leaves the old or the new version, never half. On Windows `ReplaceFileW` keeps the
  file's permissions and attributes. Read-only files and everything inside `.git` are refused. There is no "create", "rename" or "delete".
- **The editor** opens files to read; Edit is a separate step. Line endings and a byte order mark stay as they were. Files that aren't UTF-8 are
  read-only. If the file changes while it's being edited, the user picks: keep mine, or use theirs. Unsaved text survives leaving the file, in memory.
- **Secrets.** The daemon sends names without values. A value is asked for one at a time, and changed one at a time, by the line it is on in the
  version the client saw; the result is parsed again and refused if any other line would change. Only `.env*` can be changed; keys and certificates can
  only be shown. On screen a value hides after 30 s, or when the app is left.

## Alternatives

- Service worker that adds the token to media requests: works in browsers, but not in every WebView, and it would hold the token.
- The token in the address: it would end up in histories and logs, and it opens everything instead of one file.
- Merging both versions on a conflict: agents rewrite whole files, and a wrong merge is worse than a question.

## Consequences

- A change shows up to about a second late.
- Two writes between the last check and the swap can still race, for some milliseconds. No file system call closes that gap on every system.
- Whoever gets a file link can read that one file while it lives. It only exists in the page that asked for it.
