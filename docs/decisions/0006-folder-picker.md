# 0006: Folder picker inside the home folder

- **Status:** Accepted (chosen by the user)
- **Date:** 2026-12-13

## Context

The user wants to create a new project or choose an existing folder as a project from the UI, including from the phone.
A browser can't read real folder paths (`showDirectoryPicker` returns a handle, not a path), and the session runs on a
device the browser may not be on. So the picker must browse folders through that device's daemon.

Rule S5 / AGENTS.md rule 5 keeps file API paths inside registered project roots. A picker has to look outside them.

Options offered to the user:
1. Folder names only, inside the user's home folder.
2. Folder names only, any drive.
3. No browsing: type or paste the path (rule stays strict).

## Decision

Option 1, as a narrow, explicit exception to S5:

- `GET /fs/dirs?path=` lists **sub-folder names** of `~/path`. Never files, sizes or contents.
- Hidden folders are skipped and refused: dot-names (`.claude`, `.gemini`, `.ssh`, …), Windows hidden/system folders,
  `AppData`, and the tree's default ignores (`node_modules`, …). This keeps agent login folders out of view (S8).
- Paths go through the same resolver as the file API: no `..`, no absolute or volume paths, links followed only while
  they stay inside home.
- `POST /projects {parent, name, git}` creates one new folder inside such a parent (name validated for Windows/macOS/
  Linux), optionally runs `git init`, and registers it. It never writes anywhere else.
- Registering an existing folder by pasted path (`POST /projects {root}`) is unchanged and may point anywhere, as before.

## Consequences

- Projects outside the home folder (e.g. on `D:\`) are added by pasting their path.
- The exception is small and tested (`internal/files/browse_test.go`, `api_test.go TestFolderPickerAndCreate`).
- AGENTS.md rule 5 and DESIGN §12 S5 name this as the only exception.
