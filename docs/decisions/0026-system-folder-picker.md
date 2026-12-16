# 0026: The system's folder picker in the desktop app

## Status
Accepted (DESIGN v0.21)

## Context
Projects are added with Tofu's folder browser (ADR 0006). It lists the folder names in the device's home folder, one level
at a time, or takes a pasted path. The user finds this awkward and wants the system's own file browser. A page in a web
browser can't get a folder's path from the system's picker, and the daemon must not open windows. The desktop app runs
on the same computer as its own daemon and can open the picker.

## Decision
1. The desktop app gets `tauri-plugin-dialog` (desktop builds only) and one command, `pick_folder(start?)`. It opens the
   system's folder picker over Tofu's window and returns the chosen path, or nothing if the user cancels. The page gets
   no permission for the plugin's own commands: only this command, like the app's other commands.
2. The project dialog shows **Choose a folder…** (existing folder) or **Choose where…** (new project) only in the desktop app,
   and only for this computer's daemon. A folder on another device is still picked with the list.
3. The chosen path goes to the daemon like a pasted one: `POST /projects {root}` for an existing folder, and
   `{parent, name, git}` for a new project. A new project's parent must still be inside the home folder (ADR 0006).
   The daemon checks both as before. The picker adds no access the paste box didn't already give.

## Consequences
- One more plugin in the desktop app, kept to a single command.
- The browser and the phone keep Tofu's folder browser.
