# 0001: psmux as the Windows multiplexer

- **Status:** Accepted. Phase 0 complete.
- **Date:** 2026-12-13
- **Tested:** psmux 3.4.0 (`20aa1d7`, 2026-10-13), Windows 11 Pro 10.0.26300, Git for Windows bash 5.x,
  Claude Code 2.1.346, agy (Antigravity CLI, Gemini 4 Neon).
  The tests used a throwaway server `-L tofu-test` and a copy of the §8.3 config.

## Decision

Use psmux as the Windows `mux.Backend`. We won't build the native ConPTY fallback (§8.5).
All of the §8.2 checklist works. Three quirks need handling in code (see below).

## §8.2 checklist results

| Use | Command | Result |
|---|---|---|
| Separate server | `-L tofu-test` | ✅ Isolated: the default server stays untouched. State lives under `%USERPROFILE%\.psmux`. |
| Config file | `-f <path>` | ✅ All §8.3 options loaded (checked with `show-options -g`). As in tmux, it only applies when the server starts. |
| List | `list-panes -a -F` with all 9 variables | ✅ Every variable is populated. Fields are tab-separated. `window_activity` is a unix timestamp. |
| Create | `new-session -d -s -c`; `new-window -d -t -n -c -e K=V -P -F '#{pane_id}' <cmd>` | ✅ `-e` (repeatable) sets env, `-P -F` prints the pane ID, and `<cmd>` runs as the pane command. |
| Input | `send-keys -l <text>`, `Enter`, `Escape`, `Down` | ✅ `-l` is literal (`;`, `$`, quotes all survive). Key names reach both agents' TUIs. |
| Capture | `capture-pane -p -t <pane> -S -<n>` | ✅ Works. |
| Kill | `kill-window -t <window>` | ✅ Works. |
| Attach | `attach -t <session>:<window>` | ⚠️ Attaches but **does not select the window**. `select-window -t <session>:<window>` works. |
| Sizes | `set -g window-size latest` | ✅ The option is accepted. Two clients attached at once. Not tested with clients of different sizes. |
| Detach | `detach-client -t <client>` | ✅ The session survives. |
| Dead panes | `#{pane_dead}` with `remain-on-exit on` | ✅ `pane_dead=1`. Without the option the window closes, same as tmux. |

## Acceptance

- ✅ `claude` and `agy` both run in psmux panes. They render correctly and take keys (Escape, arrows, Enter, `/exit`).
- ✅ Two terminals attached to one session at the same time.
- ✅ Agents survive closing all terminals. The attached console was force-killed while `claude` was running, and the pane kept running with no stale client left behind.
- ➡️ Hook + statusline + transcript fixtures moved to the start of Phase 3 (spec v0.3.1). Phases 1–2 don't use them, and capturing with the real `tofu hook`/`tofu statusline` avoids building a throwaway logger.

## Quirks Tofu MUST handle

1. **Attach target.** `attach -t <s>:<w>` doesn't select the window. psmux has no grouped sessions (`new-session -t` makes
   an unrelated session), and pane IDs are numbered per session (`%1` in every session). Solved in ADR 0002: one
   session per agent, always targeted by session name.
2. **`#{pane_dead_status}` is always 0** (an `exit 3` reported 0). Don't rely on exit codes from psmux.
3. **Dropped first character, once.** `send-keys -l claude` into a bash pane reached bash as `laude`. This happened once
   and didn't reproduce in 6 more tries (fresh pane, idle pane, right after resize). Agents are launched as the window
   command, not typed. Phase 1 should still capture after `SendText` and keep an eye on this.
4. **Enter in the same chunk as text is dropped by the attach client.** When `echo x\r` reaches `psmux attach` through
   ConPTY as one write, the text arrives but the Enter doesn't. A lone `\r` works. xterm.js sends keypresses one by one,
   so typing is fine. Multi-line pastes through the PTY bridge may lose their Enters. REST `/input` uses `send-keys`
   and isn't affected. Revisit in Phase 2 (e.g. split pastes, or bracketed paste).

## Notes

- winget puts `psmux.exe` in `%LOCALAPPDATA%\Microsoft\WinGet\Packages\marlocarlo.psmux_*\` with `psmux`/`pmux`/`tmux`
  aliases. The daemon should resolve the binary with `exec.LookPath("psmux")` and allow a config override.
- Each pane spawns its own `conhost`/ConPTY process. That's expected.
