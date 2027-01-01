# Tofu: Design Spec

> A personal, CLI-first workspace for running coding agents (Claude Code, Antigravity CLI) in parallel on Windows, controllable from PC, laptop and phone.
>
> **Status:** v0.17.1 (Phases 3 to 10 implemented). Living document: change it as decisions change.
> **For users:** how to use Tofu is in [MANUAL.md](MANUAL.md); this document is how it is built.
> **Conventions:** **MUST / SHOULD / MAY** are requirements. **[VERIFY]** marks a fact that Phase 0 or the relevant phase must confirm before code depends on it. **[DECISION]** marks a choice made in this spec that can still be changed.

---

## 0. Assumptions

| # | Assumption | Source |
|---|---|---|
| A1 | PC and laptop both run **Windows 10/11**. Windows is the primary platform. | User |
| A2 | Interactive shell in every pane is **Git Bash** (Git for Windows). | User |
| A3 | Adobe suite (After Effects etc.) and its MCPs run **only on the PC**. | User |
| A4 | Phone is an **old Android**; must be Android 7+ (SDK 24) for the Tauri app, browser otherwise. | User / Tauri docs |
| A5 | No device is always on. PC is left on only for specific tasks. | User |
| A6 | Agents: **Claude Code** (subscription login) and **Antigravity CLI `agy`** (Google account login). | User |
| A7 | Linux/macOS support is **wanted but secondary**: same code, different multiplexer backend. | User |
| A8 | A VPS exists but is **not part of the core**. | User |

---

## 1. Summary

Tofu is a Go daemon (`tofu`) that runs on each Windows machine, keeps agent sessions alive inside a terminal multiplexer (**psmux** on Windows, **tmux** elsewhere), and serves a web UI over **Tailscale**. The same Svelte frontend runs in a **Tauri** desktop app (PC, laptop) and a **Tauri Android** app (phone). Sessions are shown as a readable chat built from agent transcripts, on the phone and on the desktop; the full terminal is one click away. The desktop also gets files, git (lazygit), a small editor, a kanban board per project and usage per task with budgets.

Tofu is a window onto the agents, not a harness. Agents always run as their official, unmodified CLIs.

---

## 2. Goals and non-goals

### Goals
- **G1. Keep the CLI rhythm.** Agents run in real terminals and stay reachable from WezTerm/any terminal via `psmux attach`.
- **G2. Persistence.** Sessions survive closing the app, switching devices, network drops.
- **G3. Remote control.** Full access from laptop and phone over a private network.
- **G4. Parallelism without chaos.** Per-session state (working / needs input / done), notifications when an agent needs you.
- **G5. One place for everything around the agent.** Files, viewers, editor, git, plans.
- **G6. Know what runs where.** Device per session, device capabilities (e.g. Adobe MCPs on the PC).
- **G7. Control spend.** Each task's share of the subscription's 5-hour and weekly windows, with a budget that warns and stops (§18).
- **G8. Work offline.** Local mode works with no network.

### Non-goals
- **N1. Not an AI harness.** No own agent loop, system prompts, tool definitions or model proxying (also required by terms, §20).
- **N2. Not a terminal emulator.** xterm.js renders; the multiplexer persists.
- **N3. Not an IDE.** The editor is for env files and small edits.
- **N4. Not multi-user.** One person, their devices.
- **N5. No direct use of agent credentials.** Tofu never reads, copies or proxies auth tokens.

---

## 3. Usage modes

| Mode | Example | Agent hosts | Controlled from |
|---|---|---|---|
| **Local** | Vibe-coding at the desk | The device in use (PC *or* laptop) | Same device |
| **Remote to PC** | Rendering in After Effects from uni | PC (left on) | Laptop and/or phone |
| **Out, both running** | Out with agents on PC and laptop | PC + laptop | Phone |

Requirements derived from the modes:
- **R1.** Local mode MUST work with no network (desktop app → `127.0.0.1`).
- **R2.** Every agent host runs its own daemon (peer model, no hub).
- **R3.** Clients MUST support connecting to several daemons at once and merging them into one view.
- **R4.** An unreachable daemon is a normal state (shown offline with last-known data), not an error.
- **R5.** A host with working agents SHOULD stay awake (§15.3).

---

## 4. Platform and environment

### 4.1 Windows (primary)

| Component | Choice | Notes |
|---|---|---|
| Multiplexer | **psmux** (`winget install psmux`) | Native Windows, ConPTY, tmux command language, ships a `tmux` alias, sets `TMUX`/`TMUX_PANE`, supports control mode `-C/-CC`. Young third-party project: compatibility validated in Phase 0. |
| Pane shell | **Git Bash** via psmux `default-shell "C:/Program Files/Git/bin/bash.exe" --login` | Same bash syntax on PC, laptop and (if ever used) the Linux VPS. |
| Daemon | Native Windows Go binary `tofu.exe` | Does **not** depend on Git Bash. |
| Daemon startup | **Per-user Scheduled Task "At log on"** [DECISION] | Not a Windows Service: services run in session 0 without the user's profile (agent logins in `%USERPROFILE%\.claude`, `.gemini`) or desktop (Adobe). |
| Keep-awake | `SetThreadExecutionState(ES_CONTINUOUS \| ES_SYSTEM_REQUIRED)` | Called by the daemon while agents work. |
| Agents | Native Windows `claude` and `agy` | Claude Code uses Git Bash for its Bash tool when Git for Windows is installed (`CLAUDE_CODE_GIT_BASH_PATH` if not found). |
| Git UI | lazygit (`winget install lazygit`) | Runs in a pane. |

Git Bash gotchas the code and docs MUST account for:
- **Path conversion.** MSYS rewrites path-like arguments. Tofu passes Windows paths to native tools and sets `MSYS_NO_PATHCONV=1` where it shells out through bash.
- **Line endings.** Each repo gets a `.gitattributes` (`* text=auto eol=lf`) via `tofu init`; `core.autocrlf` documented in setup.
- **Paths in the UI.** Stored as native Windows paths; displayed as-is (optional POSIX display toggle, P2).

### 4.2 Linux / macOS (secondary)
- Multiplexer: **tmux ≥ 3.3**. Daemon startup: `systemd --user` unit (Linux) or `launchd` agent (macOS). Keep-awake: `systemd-inhibit` / `caffeinate -i`.
- Same daemon code; differences live behind interfaces (`mux.Backend`, `power.Inhibitor`, `autostart`).

### 4.3 Phone
- Android 7+ (SDK 24): Tauri Android app. Older or problematic WebView: open the web UI in the phone's browser.
- Tailscale Android app MUST be connected for remote access.
- Keep **Android System WebView** updated from the Play Store.

---

## 5. Architecture

### 5.1 Topology (peer model)

```
        Phone (client)                     Laptop (client + host)                  PC (client + host)
 ┌──────────────────────────┐     ┌────────────────────────────────┐     ┌────────────────────────────────┐
 │ Tauri Android / browser  │     │ Tauri desktop ──► 127.0.0.1    │     │ Tauri desktop ──► 127.0.0.1    │
 │ merged view of all       │     │ tofu daemon + psmux + agents   │     │ tofu daemon + psmux + agents   │
 │ reachable daemons        │     │                                │     │ (+ Adobe MCPs)                 │
 └───────────┬──────────────┘     └───────────────┬────────────────┘     └───────────────┬────────────────┘
             └──────────── HTTPS/WSS over Tailscale (tailscale serve) ────────────────────┘
 Notifications: each daemon ──► ntfy topic ──► phone (independent of which hosts are on)
```

### 5.2 One host

```
┌──────────────────────────────── Host (Windows) ────────────────────────────────┐
│                                                                                │
│  psmux server "-L tofu"                                                        │
│   └─ session tofu-<project>  └─ window <agent>-<sid>  (Git Bash → claude/agy)  │
│          ▲ attach (ConPTY) / send-keys / capture-pane / list-panes             │
│  ┌───────┴────────────────────── tofu daemon ─────────────────────────────┐    │
│  │ mux backend │ PTY bridge │ agent adapters │ ingest (hooks/statusline)  │    │
│  │ state machine │ usage & limits │ files & watcher │ board │ devices     │    │
│  │ notifier │ power inhibitor │ auth │ store (SQLite) │ HTTP/WS API        │    │
│  └────────────────────────────────┬───────────────────────────────────────┘    │
│        ▲ tofu hook / tofu statusline (short-lived CLI calls from agents)        │
│                                   │ 127.0.0.1:47800                            │
│                     tailscale serve --bg 47800  →  https://<host>.<tailnet>.ts.net │
└────────────────────────────────────────────────────────────────────────────────┘
```

### 5.3 Process model
- **One binary**, `tofu`, with subcommands (§22). `tofu daemon` is long-running; `tofu hook …` and `tofu statusline …` are short-lived processes started by the agents that forward JSON to the daemon over localhost.
- **The multiplexer owns the agent processes.** Restarting the daemon MUST NOT kill agents; on start the daemon re-discovers sessions from psmux/tmux (§8.4).
  ACP agents (ADR 0037) are the exception: their processes end with the daemon, which resumes them when it starts again (ADR 0044).
- **Binary name.** `tofu` collides with OpenTofu's CLI (`tofu`). [DECISION] Keep `tofu`; the name is a build constant, so it can be renamed (e.g. `tofud`) if OpenTofu is ever installed.

---

## 6. Repository layout

```
tofu/
├── AGENTS.md                 # instructions for coding agents (agy reads this)
├── CLAUDE.md                 # imports AGENTS.md for Claude Code
├── docs/
│   ├── DESIGN.md             # this file
│   ├── decisions/            # ADRs: NNNN-title.md
│   └── samples/              # captured hook/statusline/transcript payloads (fixtures)
├── daemon/                   # Go module: github.com/<you>/tofu/daemon
│   ├── cmd/tofu/             # main: subcommands
│   └── internal/
│       ├── api/              # HTTP + WS handlers, auth middleware
│       ├── mux/              # Backend interface; psmux.go, tmux.go, fake.go
│       ├── ptybridge/        # attach clients in a PTY/ConPTY, stream to WS
│       ├── session/          # registry, state machine
│       ├── adapters/         # adapter interface; claude/, agy/
│       ├── ingest/           # hook + statusline intake
│       ├── usage/            # transcript token reader, quota split (§18)
│       ├── files/            # tree, read/write, watcher, path guard
│       ├── board/            # .tofu/ cards & roadmap
│       ├── device/           # device info, MCP discovery, discovery of peers
│       ├── notify/           # ntfy
│       ├── power/            # sleep inhibitor per OS
│       ├── autostart/        # scheduled task / systemd / launchd
│       ├── config/           # TOML config
│       └── store/            # SQLite
├── web/                      # Svelte 5 + Vite + TypeScript SPA
│   └── src/{lib,views,components,stores,api}
└── app/                      # Tauri 2 (desktop + Android); frontendDist → ../web/dist
    └── src-tauri/
```

---

## 7. Tech stack

| Area | Choice | Notes |
|---|---|---|
| Daemon language | **Go 1.27.5+** (`go.mod`; kept on the latest patch release, checked with `govulncheck`) | Single static binary per OS, no runtime. |
| PTY (cross-OS) | **`github.com/aymanbagabas/go-pty`** [DECISION] | Unix PTY + Windows ConPTY behind one API. Alternative: `creack/pty` (Unix) + a ConPTY lib. ConPTY needs Windows 10 1809+. |
| WebSocket | `github.com/coder/websocket` | |
| HTTP router | stdlib `net/http` (Go 1.22 patterns) | |
| File watching | standard library: a look each second at what is on screen | no fsnotify: it blocks renames and deletes on Windows (ADR 0010) |
| Storage | SQLite via **`modernc.org/sqlite`** | Pure Go, no cgo: easy Windows builds. |
| Config | TOML (`github.com/BurntSushi/toml`) | |
| Frontend | **Svelte 5 + Vite + TypeScript**, plain SPA [DECISION] | No SvelteKit (Tauri wants static assets). Change before Phase 1 if you prefer React. |
| Terminal | **`@xterm/xterm`** + `@xterm/addon-fit`, `@xterm/addon-webgl` (fallback canvas/DOM) | |
| Panels | `paneforge` | Resizable splits. |
| Editor | **CodeMirror 6** | |
| Markdown | `markdown-it` | code files are coloured by CodeMirror; no Shiki |
| PDF | **pdf.js** (`pdfjs-dist`) | |
| Audio | `<audio>` + **wavesurfer.js** | |
| App shell | **Tauri 2** (desktop + Android) | Android minSdk 24 (default). Needs Android Studio, SDK, NDK, JDK 17. |
| Network | **Tailscale** + `tailscale serve` | HTTPS cert on `*.ts.net`, tailnet only. |
| Notifications | **ntfy** (ntfy.sh with a secret topic, or self-hosted) | |
| Package manager | pnpm | |

---

## 8. Session backend (multiplexer)

### 8.1 Interface

```go
type Backend interface {
    Name() string                                  // "psmux" | "tmux"
    EnsureServer(ctx) error                        // start server "-L tofu" with Tofu's config
    ListPanes(ctx) ([]Pane, error)                 // all panes with stable IDs + format fields
    NewSession(ctx, NewSessionOpts) (Pane, error)  // session, window name, cwd, env, command (ADR 0002)
    KillSession(ctx, session string) error
    SendKeys(ctx, target string, keys ...string) error   // target = session name, never a bare pane ID
    SendText(ctx, target, text string) error             // literal text, one line (send-keys -l --)
    Capture(ctx, target string, history int) (string, error) // visible screen + history lines above it
    AttachCommand(session string) []string               // argv run inside a PTY for streaming
}
```

`Pane` carries stable IDs (`$session`, `@window`, `%pane`), names, `pane_current_command`, `pane_pid`, `pane_dead`, `window_activity`, size.

### 8.2 Commands Tofu relies on (Phase 0 checklist)

All invoked as `<mux> -L tofu -f <tofu.conf> …`.

| Use | Command | psmux status |
|---|---|---|
| Separate server | `-L tofu` | ✅ (ADR 0001) |
| Config file | `-f <path>` | ✅ applied at server start (psmux also reads `~/.psmux.conf`, `~/.tmux.conf`) |
| List | `list-panes -a -F '#{session_id}\t#{window_id}\t#{pane_id}\t#{session_name}\t#{window_name}\t#{pane_current_command}\t#{pane_pid}\t#{pane_dead}\t#{window_activity}'` | ✅ all 9 populated; `#{pane_dead_status}` always 0 |
| Create | `new-session -d -s <name> -c <cwd>`; `new-window -d -t <session> -n <name> -c <cwd> -e KEY=VAL -P -F '#{pane_id}' <cmd>` | ✅ |
| Input | `send-keys -t <pane> -l <text>`; `send-keys -t <pane> Enter`; `send-keys -t <pane> Escape` | ✅ |
| Capture | `capture-pane -p -t <pane> -S -<n>` | ✅ |
| Kill | `kill-window -t <window>` | ✅ |
| Attach | `attach-session -t <session>` then `select-window -t <window>` (`attach -t <session>:<window>` does **not** select the window) | ✅ via `select-window` |
| Sizes | `set -g window-size latest` | ✅ accepted; mixed client sizes untested |

If `-L` is unsupported: use a dedicated session-name prefix `tofu-` on the default server. If a format variable is missing: degrade that feature (e.g. no activity time), don't fail.

### 8.3 Tofu's multiplexer config (`%APPDATA%\tofu\mux.conf`, `~/.config/tofu/mux.conf`)

```tmux
set -g default-shell "C:/Program Files/Git/bin/bash.exe" --login   # Windows only
set -g history-limit 50000
set -g window-size latest
set -g mouse on
set -g escape-time 10
set -g status off          # one window per session; the UI names each pane
set -g default-terminal "tmux-256color"   # tmux; psmux sets TERM=xterm-256color itself
```

### 8.4 Naming and discovery
- **Multiplexer session per agent** (ADR 0002): `tofu-<projectSlug>-<aid6>`, one window `<kind>-<aid6>` (e.g. `claude-a1b2c3`). `aid6` = last 6 chars of the agent's ULID, lowercased. Shells and lazygit are agents of kind `shell`.
- Every agent window is created with env vars:
  - `TOFU_SESSION_ID=<session ulid>`, `TOFU_AGENT_ID=<agent ulid>`, `TOFU_DEVICE=<deviceName>`, `TOFU_PROJECT=<slug>`, `TOFU_API=http://127.0.0.1:47800`.
- On daemon start and every 2 s: `ListPanes` → reconcile; multiplexer sessions re-link to stored agents by multiplexer session name (reviving one wrongly marked ended); stored agents with no multiplexer session (or a dead pane) become `ended` (and their session, once all its agents have); unknown panes are shown as "untracked". If listing fails, nothing changes.

### 8.5 Fallback backend
If psmux fails Phase 0, implement `native` backend: the daemon owns ConPTYs directly (Tofu becomes the multiplexer). Trade-off: sessions die when the daemon restarts. Not built unless needed.

---

## 9. Agent adapters

### 9.1 Interface

```go
type Adapter interface {
    ID() string                                      // "claude" | "agy"
    Detect(ctx) (Installed, error)                   // binary path, version
    LaunchCommand(opts LaunchOpts) []string          // argv run in the pane (interactive, no -p)
    InstallIntegration(ctx, scope Scope) error       // hooks + statusline chaining, idempotent
    UninstallIntegration(ctx, scope Scope) error
    OnHook(ev RawEvent) []StateEvent                 // map hook JSON → state events
    OnStatusline(payload []byte) (Snapshot, error)   // map statusline JSON → usage/state snapshot
    TranscriptPath(s *Session) string                // from hook/statusline payloads
    ParseTranscriptLine(line []byte) (Message, bool) // loose parsing; unknown → skip
    InterruptKeys() []string                         // e.g. ["Escape"]
}
```

Rules: parse JSON loosely (unknown fields ignored, missing fields tolerated). Every payload type has a fixture in `docs/samples/` captured from the real tool in Phase 4/5.

### 9.2 Claude Code

| Item | Spec |
|---|---|
| Launch | `claude` (optionally `--model <alias\|name>`, `--effort low\|medium\|high\|xhigh\|max`, `--resume <id>`; verified on 2.1.347). **Interactive only.** Tofu MUST NOT use `claude -p` / Agent SDK for core flows: their billing has moved between subscription limits and separate credit pools during 2026; interactive Claude Code keeps using normal subscription limits. |
| Hooks file | User scope `~/.claude/settings.json` (`%USERPROFILE%\.claude\settings.json`). Tofu merges entries; never removes others. |
| Hook handler | `{"type":"command","command":"<path>/tofu.exe","args":["hook","claude"],"async":true,"timeout":5}`: no shell, and `async` makes Claude ignore the output (ADR 0007). Reads stdin JSON, adds `TOFU_AGENT_ID` and the start time, POSTs to the daemon, prints nothing, exits 0 within 1 s. Does nothing in sessions Tofu didn't start. |
| Events used | `SessionStart` (source: startup/resume/clear/compact/fork), `UserPromptSubmit`, `PermissionRequest`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Stop`, `StopFailure`, `Interrupt`, `SubagentStart`, `SubagentStop`, `SessionEnd`. `StopFailure` is mapped from the docs, not captured. |
| Common fields | `session_id`, `transcript_path`, `cwd`, `hook_event_name`, `permission_mode`. |
| Needs-input signal | `PermissionRequest` (immediate; also fires for `AskUserQuestion`), answered when `PostToolUse` for the same tool arrives or the statusline shows progress. `Notification` (`notification_type` = `permission_prompt`, `elicitation_dialog`, `elicitation_url_dialog`, `agent_needs_input`) is the fallback: it arrives ~6 s late. `idle_prompt` → idle. |
| Statusline | `statusLine: {"type":"command","command":"tofu statusline claude --chain \"<previous command>\""}`. Payload fields used: `session_id`, `session_name`, `transcript_path`, `model.id`, `workspace.current_dir`, `workspace.git_worktree`, `version`, `cost.total_cost_usd`, `cost.total_duration_ms`, `cost.total_lines_added/removed`, `context_window.{total_input_tokens,total_output_tokens,context_window_size,used_percentage,current_usage}`, `rate_limits.{five_hour,seven_day,spend_limit}.{used_percentage,resets_at}`, `worktree.*`. Updates are event-driven, debounced 300 ms; a slow script is cancelled, so the command MUST return in < 100 ms. |
| Transcript | `transcript_path` from payloads (`~/.claude/projects/<encoded-path>/<session-uuid>.jsonl`). Format undocumented → fixtures + loose parser. Up to 80 MB with lines of 1–2 MB seen, so it is read in pages from the end. The file appears with the first message. A tool call is written before its permission dialog opens. |
| Dialogs | Not in any payload: read from the screen (§9.6). |
| Interrupt | `Escape` key. |
| Complement | Claude's own Remote Control works alongside Tofu; Tofu doesn't replace it. |

### 9.3 Antigravity CLI (`agy`)

| Item | Spec |
|---|---|
| Launch | `agy` (interactive; optionally `--model <id>`, `--effort none\|low\|medium\|high\|xhigh\|max`, `--mode accept-edits\|auto\|plan`; verified on 1.5.31). `agy models` lists the model ids and names, one `id<TAB>name` per line (`docs/samples/agy/models.txt`). Most models are listed once per effort (`gemini-4-neon-high`, "Gemini 4 Neon (High)"): Tofu reads them as a base model with its efforts (an id ending in `-<effort>` and a name ending in `(<Effort>)`; "Orchestrator (Neon)" is no effort), and never sends `--effort` next to an id that fixes one. Headless `agy -p --output-format stream-json` exists but has a known bug of printing nothing without a TTY; not used in core. |
| Hooks file | Global `~/.gemini/config/hooks.json` (`~/.gemini/antigravity-cli/settings.json` hooks are **not** loaded). Workspace `.agents/hooks.json` MAY be used per project. |
| Hook format | Top level: hook name → `{ "enabled": true, "<Event>": [ handlers ] }`. Handlers: `{"type":"command","command":"tofu hook agy","timeout":5}`. |
| Events used | **`SessionStart` only** [DECISION]. Its output is optional, so it can't change agent behavior. `Stop`/`PreToolUse` require a `decision` in the output and are **not** used: a passive observer must not risk altering the loop. |
| Hook input | camelCase: `conversationId`, `workspacePaths`, `transcriptPath`, `artifactDirectoryPath`, `modelName`, `hookEventName`, `cwd`. Used to link `conversationId` ↔ `TOFU_SESSION_ID`. |
| Statusline | In `~/.gemini/antigravity-cli/settings.json`: `"statusLine": {"type":"command","command":"tofu statusline agy --chain \"<previous>\"","stack_with_default":true}`. Run via `sh -c` (`cmd /c` on Windows), sent whenever agent state changes. |
| Statusline fields used | `conversation_id`, `conversation_title`, `transcript_path`, `model.id`, `workspace.current_dir`, `version`, `context_window.*` (same shape as Claude), `agent_state` (`idle`, `working`, `tool_use`, `reviewing`, `authenticating`, `initializing`, `error`), `tool_confirmation_pending`, `pending_input_count`, `subagents[]`, `task_count`, `quota.<bucket>.{remaining_fraction\|remaining_amount, reset_time, reset_in_seconds}`, `cost.{total_usd, estimated}`, `email`, `plan_tier`. |
| Needs-input signal | `tool_confirmation_pending == true`, also set when a subagent asks. (`pending_input_count` counts messages the user queued, so it is not a signal.) Questions (`ask_question`) only show as `tool_use`, so while agy works the screen is checked for a dialog too (§9.6). |
| Account quota | From the statusline's `quota` (§18). `agy usage --json` (agy ≥ 1.5.22) gives the same buckets (`gemini-5h`, `gemini-weekly`, `3p-5h`, `3p-weekly`), sends no message and spends no tokens. Read around ACP turns (ADR 0043) and when the user opens Usage (ADR 0046); never polled in the background. agy reports no cost. |
| Transcript | `transcript_path` (`~/.gemini/antigravity-cli/brain/<conversation-id>/.system_generated/logs/`): the hook gives `transcript_full.jsonl`, next to it is a shortened `transcript.jsonl` with the arguments JSON-encoded twice; the parser reads both. The results of a step's *n* calls are the next *n* steps. Format undocumented → fixtures + loose parser. |
| Resume | `agy --conversation <id>` (verified on 1.5.30; it reports the same conversation id again). |
| Input | The input box drops `“ ” ’ — … • → €` and similar; Tofu replaces them (ADR 0008). |
| MCP config | `~/.gemini/config/mcp_config.json` (`mcpServers`; an HTTP server's address is `serverUrl`), changed with `agy mcp add\|remove`. User skills: `~/.gemini/config/skills/<name>/SKILL.md` (also `~/.agents/skills`). Verified on 1.5.30 (§19.1). |
| Interrupt | `Escape` (verified on 1.5.30). |
| Clear | `/clear`, "Clear conversation and start a new one" (verified on 1.5.31, `docs/samples/agy/screen-clear.txt`); the new conversation id comes with the next statusline. Claude Code's is `/clear` too (`SessionStart` source `clear`). |

### 9.4 Statusline chaining
`tofu statusline <agent> --chain "<cmd>"`:
1. Read stdin fully (max 1 MB).
2. POST to `TOFU_API/internal/statusline/<agent>` (or the local daemon from config when run outside Tofu, without `X-Tofu-Agent`) with a 150 ms timeout; ignore failures.
3. If `--chain` is set: run it with the same stdin, in the shell the agent would have used (Git Bash for Claude, `cmd` for agy), and pass on its
   output and exit code. Otherwise print a compact default line (`◆ tofu · $<cost> · <ctx%>`); outside Tofu print nothing.
4. Exit 0 unless the chained command failed.

`tofu integrate` records the user's previous statusline command and passes it via `--chain` (as `b64:<base64url>`, which needs no quoting in
any shell), so the user's own status line keeps working and `--remove` can restore it.

### 9.5 Subagents (Phase 3 live status, Phase 5 transcripts)

| | Claude Code | agy |
|---|---|---|
| Start / stop | `SubagentStart` / `SubagentStop` hooks (`agent_id`, `agent_type`). `Stop` lists the ones still running in `background_tasks`. The description is in `<agent>.meta.json` next to the transcript, so no `PreToolUse` is needed | statusline `subagents[]`: `{name, role, model, status: running \| completed}`, no ids (Tofu uses the position) |
| Transcript | `<parent transcript without .jsonl>/subagents/agent-<agent_id>.jsonl` | its own conversation folder under `brain/`; the parent's `.system_generated/subagents/<id>.json` gives `conversationId` and `spawnStepIndex`, whose order matches the statusline's |

Claude also reports a `SubagentStop` with an empty type after every turn (internal helpers that never had a start): ignored. agy subagents fire
their own `SessionStart`, recognisable by `rootConversationId != conversationId`: ignored.

Subagents are read-only in Tofu: no terminal, no input. Unknown or missing fields degrade to "a subagent is running".

### 9.6 Reader view (Phases 5 and 5.1, ADR 0008)

**Conversation.** The daemon turns each transcript line into items that are the same for every agent:
`{id, kind: user|text|thinking|tool|result|note, at, text, ref, error, tool}`. A `tool` has a `kind` (`run`, `read`, `edit`, `write`, `search`,
`web`, `agent`, `ask`, `plan`, `steps`, `internal`, `other`), a title and the detail worth showing (command, edits, questions). Calls and results
are joined by `ref`. Unknown lines are skipped. Long texts are cut and marked `cut`; the terminal has the rest.

- Files are read from the end in pages. The cursor is a byte offset, so it stays valid while the agent keeps writing.
- `conversation` names what the cursor refers to. After `/clear` or a resume elsewhere the answer says `reset` and the client starts over.
- Only the agents' own log folders are read (S12).

**Progress.** `{goal: {text, state: active|met|failed, reason}, steps: [{title, state: pending|in_progress|completed}]}`: where the conversation
stands now. It comes with every page except older ones, because it may have been set long before what the page shows. The daemon reads each
file once from its start (0.1 s for 76 MB) and then only what is added. What is finished goes away when the user says something else.
Tofu only shows it: it never sets a goal, edits a list, or acts on either.

| | Claude Code | agy |
|---|---|---|
| Steps | `TaskCreate` (the id is in the result's `toolUseResult.task`) and `TaskUpdate`; or `TodoWrite`. **Off by default in current models** (2.1.347: Opus 5.5 and Haiku 5.5 have no such tool); the user turns them on with `CLAUDE_CODE_ENABLE_TODO_TOOLS=1`. Tofu doesn't set it (§20 rule 3) | `update_steps`: the whole list each time, `status` = `pending`, `in_progress`, `done` |
| Goal | `/goal`: `goal_status` attachments. With `sentinel`, the user set (`met: false`) or cleared (`met: true`) it; without, the verdict after a turn: `met`, `failed`, or neither = not yet | none |
| Images | in the transcript, base64 | files in the conversation's folder; a `file:` URL for what the agent opened, a plain path for what the user attached |

**Images** that the user sent, or that the agent opened or captured, are counted in the item (`images`) and fetched one by one (§11.1, S13).
Other attachments (PDFs) are only counted (`files`).

**Dialogs** (permissions, plans, questions, menus like `/model`, "trust this folder?") are read from the screen and answered with arrow keys +
Enter. Nothing is confirmed unless the screen still shows what the user saw, with the cursor on their choice.

**Messages** are typed as the user would, with real line breaks, and refused while a dialog is open.

---

### 9.7 Teams (orchestra mode, ADR 0024, ADR 0025, ADR 0028)

A session is **Solo** (the user talks to each agent) or an **Orchestra**: an org chart stored on the session
(`sessions.team`): one `orchestrator` and 1 to 15 roles, each `{role, kind, model?, effort?, mode?, max ≤ 6, note?,
reports_to?, context?, subagents?, worktree?, brief?, device?, x?, y?}` (role names `[a-z0-9-]`, up to 24 characters; no shell).
`reports_to` names the role's **lead** (empty: the orchestrator), up to 4 levels deep, no loops; roles under the same lead
work side by side. `context` is the user's instructions for the role (≤ 6000), `subagents` says it may start subagents,
`worktree` gives each new agent of that role its own git worktree and branch (`tofu/<role>-<id>`) so parallel edits don't collide,
`brief` is what a new agent of the role is told first (≤ 10000, built by the client from those), `x`/`y` its place in the
graph. `claude_auto` lets handoffs reach Claude agents without asking; `plan_first` marks a team whose orchestrator settles
the architecture with the user first; `blueprint` names the blueprint it came from.

- **Start.** `POST /sessions` with `team` starts the orchestrator with its model and effort and types in `task`: the user's
  goal (optional) plus a brief naming its reports, its instructions and the commands. With `plan_first` the brief asks it to
  ask the user questions (with its own question tool, §9.6) until the architecture is settled, write the plan down and wait
  for the user's OK before any handoff; Tofu enforces nothing. The client builds the briefs and shows them before starting;
  the daemon adds nothing. Every agent of a team gets `TOFU_TEAM_KEY`, a random key per start; the daemon keeps its SHA-256.
- **Handoffs.** Inside an agent, `tofu team ask [--fresh|--continue] [--worktree W] [--file PATH|-] <role|agent> "<task>"` hands out a task to one of the caller's **direct
  reports** (403 otherwise, and for an agent with none): Tofu types it into an idle agent of that role, or starts one if the
  role has room (409 when all are busy or it is full). `--fresh` clears an idle `claude`/`agy` agent (`/clear`) and waits for
  its new conversation before sending the role's `brief` + task; `--worktree` targets or creates a named worktree. A new agent gets its role's `brief` and the task in one message; the
  agent's own `task` is the task alone. A handoff carries `by`, the role that handed it out, and once done records `files`
  (relative paths edited/written in that turn, from its transcript), `tokens`, `worktree` and `branch`. A task for
  a Claude agent waits in `approval` until the user sends it (maybe edited) or refuses it, unless `claude_auto`.
  States: `approval` → `starting` → `sent` → `working` → `done` | `needs_input` | `ended`; `refused`. `tofu team wait <id> [<id>...] [--any] [--full]`
  blocks up to 9 minutes until all (or `--any`) handoffs settle and prints duration, tokens, branch, files changed and the agent's answer
  (clipped to 8k chars by default, `--full` up to 30k chars). While it blocks, the caller's view carries `waiting: [roles]`; clients show it as "Waiting for <role>"
  instead of working. Its state stays `working` (§10.1): the flag is only for the eye. `tofu team` (read-only for all roles) lists the team (without
  briefs and places), its agents (with context %, tokens and worktree/branch) and tasks (with files changed); `tofu team clear <agent>` clears an idle agent's context (`/clear`); `tofu team stop <agent>` stops one (the orchestrator, or the agent's lead).
- Tofu never writes to an agent by itself: it relays only what the orchestrator or a lead asked to hand out, through the
  agent's own input. Handoffs are persisted in SQLite (`handoffs` table, `ON DELETE CASCADE` on `sessions`) so team history
  survives daemon restarts. Leads can inspect and integrate isolated worker branches with `tofu team diff <id|agent|wt> [path]`
  and `tofu team merge <id|agent|wt> [--remove]` (refuses uncommitted worktrees), cancel open handoffs with `tofu team cancel <id>`,
  and configure per-role 5h budgets (`warn_pct`, `stop_pct`) on `Member`. `HandNeeds` carries `reason` (`question` | `budget` | `auth`);
  a wait goes on for a minute while the user answers a `question`. Tofu's own git calls take no optional locks (ADR 0049).
- **After a clear (ADR 0054).** An agent whose context was cleared, by anyone, gets its role again before the next message, as visible text.
  `--continue` keeps the context, also for a role marked `fresh`. A task records its `conversation` and its answer when it is done, so the **Done**
  panel shows them after any number of clears.
- **Checked (ADR 0054).** `done` means the turn ended. `verified` (`passed` | `failed`, with `verified_by` and `verify_note`) means the project's
  checks ran: `tofu team verify <id>`, **Run checks**, finishing a task card, or a merge.
- **Merge queue (ADR 0054).** One merge at a time per project (`merges` on the session: `waiting` | `updating` | `checking` | `merging`). The branch
  takes in main in its worktree, the checks run on both together, and that goes into main; anything else leaves main as it was.
- **May be stuck (ADR 0054).** `quiet_since` on an agent: working without progress for 10 minutes, 30 with a command running. It is only told.
- An orchestrator with handoffs waiting for approval counts as needing the user (notifications, §14).
- **Blueprints** (ADR 0025): a saved architecture, `{id, name, team, source}`, where `team` keeps the members (links,
  instructions, places) and `plan_first`, and nothing else: no goal, no project, no `claude_auto`, no briefs. A device keeps
  its own in its database (`source: "device"`); a project may hold some in `.tofu/blueprints/<slug>.json` (`source:
  "project"`, slug `[a-z0-9-]`, ≤ 40), read and written only through the board's path checks (S5), so they travel with git.

**Who talks to whom (ADR 0045).** In the chat, what an agent told another is one line, never a bubble (those are the user's): `Orchestrator →
Frontend · title · state`, which opens the whole text and links to the other chat. Tasks, and answers sent back, come from the handoffs, not
from guessing in the text. A task that waits for the user's approval is always shown in full where it is approved. Under the agent's name:
who it reports to and whom it leads.

## 10. State and data model

### 10.0 Model (ADR 0004)

```
Project      folder on this host (usually a git/GitHub repo; non-git allowed, shown as unversioned)
 └─ Session  one piece of work, shown like a chat; holds one or more agents, possibly mixed (claude + agy)
     └─ Agent      one agent process (claude | agy | shell) in its own multiplexer session (ADR 0002); attachable
         └─ Subagent   spawned inside an agent's process; read-only: type, task, status, duration, transcript
```

- **Projects** live in SQLite, managed from the UI/CLI (`POST /projects`, `tofu project add`). `config.toml` `[[projects]]`
  are imported at start (source `config`). A built-in **Scratch** project (`<data dir>/scratch`) holds quick chats; every
  session belongs to a project. Removing a project only unregisters it (and its session history); files are never touched.
  A project can be **archived** (Scratch too, ADR 0022): it moves to a folded "Archived" list in Projects, is left out of New session,
  and its history leaves the sidebar; nothing is deleted, and starting a session in it brings it back.
- **Sessions** are live while any agent runs. When the last agent ends, the session ends (history); adding an agent to an
  ended session reopens it. A session in which nothing happened is not kept (ADR 0021): when it ends and none of its agents had
  a conversation (its transcript holds no message, and no tokens were counted), it is deleted instead. A session the user ends
  (End, stopping its last agent, an agent that fails to start) goes at once; one whose agents exited by themselves goes after a
  minute, so Reconcile can still revive agents the multiplexer failed to list; the hourly pruning (and the daemon's start) also forgets
  any ended session that is empty and ended over a minute ago, older ones included. When Tofu can't tell, it keeps it. Ended sessions are pruned after `sessions.retention_days` (default 30, 0 = keep). Pruning and
  manual delete remove only Tofu's rows, never the agents' own transcripts.
- **Agents** keep a pointer to the agent's own conversation (`agent_session_id`, `transcript_path`, from Phase 3), so ended
  agents can be resumed (`claude --resume <id>`, `agy --conversation <id>`): same agent row, new process, same conversation. Refused while another agent has that conversation open. Conversations stay on the host that ran them (§19).
- **Subagents** come from hooks/statusline (Phase 3) and transcripts (Phase 5); see §9.5.
- Tofu never coordinates agents with each other (§20). Several agents in one session share the project folder and
  `AGENTS.md`; the user directs each (e.g. one on frontend, one on backend).

### 10.1 Agent state machine

States belong to **agents**. A session shows the most urgent state of its agents
(needs_input > error > auth_required > over_limit > working > idle > starting > ended).

```
starting ──► idle ◄──────────────► working
   │          ▲ │                     │
   │          │ └──► needs_input ◄────┘
   │          │          │
   ▼          └──────────┘
 error   auth_required   over_limit   ended (pane dead / SessionEnd)
```

| Event | Claude source | agy source | → State |
|---|---|---|---|
| Registered | `SessionStart` | `SessionStart` hook / first statusline | idle |
| Prompt sent | `UserPromptSubmit` | `agent_state` ∈ {working, tool_use, reviewing} | working |
| Goes on by itself | `PreToolUse` of the agent itself while idle | (as above) | working |
| Needs you | `PermissionRequest`; `Notification` (permission/elicitation/needs_input) as fallback; a dialog on screen while starting | `tool_confirmation_pending`; a dialog on screen while starting or working | needs_input |
| Answered | the user's answer in Tofu, `PostToolUse` of that tool, or progress in the statusline | `tool_confirmation_pending` gone | working |
| Turn done | `Stop` with no subagent in `background_tasks` | `agent_state=idle` after working, no subagent running | idle + `attention=true` |
| Interrupted | `Interrupt` | (looks like turn done) | idle |
| Failure | `StopFailure` | `agent_state=error` | error |
| Auth | `StopFailure` (authentication_failed…), `Notification` auth_storage_failure | `agent_state=authenticating` for > 15 s (agy passes through it on every start) | auth_required |
| Limit hit | usage engine | usage engine | over_limit |
| Gone | `pane_dead` | `pane_dead` | ended |

`attention` is cleared when any client has the session on screen (`POST /sessions/{s}/seen`) or a new turn starts.

An agent whose turn ended while its subagents keep running stays `working`. One that left commands running is `idle` with `background` naming them
(Claude's `Stop`, ADR 0053): it takes messages, and is shown as busy. Hooks run in parallel, so each report carries its start time and
older ones never undo a newer turn change. Reports from another conversation than the linked one are ignored (an agent started from this
agent's shell inherits `TOFU_AGENT_ID`), unless they announce a switch (`/clear`, resume).

### 10.2 SQLite schema (per host, `%LOCALAPPDATA%\tofu\tofu.db`, `~/.local/share/tofu/tofu.db`)

```sql
CREATE TABLE projects (
  id TEXT PRIMARY KEY,                -- slug
  name TEXT, root TEXT NOT NULL,
  source TEXT NOT NULL,               -- builtin | config | api
  vcs TEXT NOT NULL DEFAULT '',       -- git | '' (unversioned)
  remote TEXT NOT NULL DEFAULT '',    -- origin URL, credentials stripped
  created_at INTEGER,
  archived INTEGER NOT NULL DEFAULT 0 -- put away (ADR 0022)
);
CREATE TABLE sessions (
  id TEXT PRIMARY KEY,                -- ULID = TOFU_SESSION_ID
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  title TEXT, created_at INTEGER, updated_at INTEGER, ended_at INTEGER,
  team TEXT NOT NULL DEFAULT '',      -- JSON org chart (§9.7); '' = solo
  limits TEXT NOT NULL DEFAULT ''     -- JSON {session_stop_pct, account_week_stop_pct?} (§18, ADR 0048)
);
CREATE TABLE agents (
  id TEXT PRIMARY KEY,                -- ULID = TOFU_AGENT_ID
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,                 -- claude | agy | shell
  state TEXT NOT NULL, attention INTEGER DEFAULT 0,
  mux_session TEXT, mux_window TEXT, mux_pane TEXT,
  agent_session_id TEXT,              -- Claude session_id / agy conversationId
  transcript_path TEXT, cwd TEXT, worktree TEXT, branch TEXT,
  task TEXT,                          -- typed in once the agent is ready (§18)
  warn_pct REAL, stop_pct REAL, sub_warn_pct REAL, -- its own budget; NULL = the default
  stop_tokens INTEGER, stop_usd REAL, -- limits for agents without a quota (§18, ADR 0051)
  cost_usd REAL NOT NULL DEFAULT 0, cost_conv REAL NOT NULL DEFAULT 0, -- reported cost: in all · of this conversation
  stopped INTEGER NOT NULL DEFAULT 0, -- reached its budget
  alert TEXT NOT NULL DEFAULT '',     -- warn | sub: past a warning, until the user looks
  model TEXT NOT NULL DEFAULT '', effort TEXT NOT NULL DEFAULT '', -- asked for at start; '' = the agent's default
  role TEXT NOT NULL DEFAULT '',      -- its part in the session's team (§9.7)
  team_key TEXT NOT NULL DEFAULT '',  -- SHA-256 of its TOFU_TEAM_KEY
  created_at INTEGER, updated_at INTEGER, ended_at INTEGER
);
CREATE TABLE subagents (
  agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  id TEXT NOT NULL,                   -- the agent's own subagent id
  type TEXT, description TEXT, state TEXT, transcript_path TEXT,
  started_at INTEGER, ended_at INTEGER,
  PRIMARY KEY (agent_id, id)
);
CREATE TABLE events (id INTEGER PRIMARY KEY, agent_id TEXT, ts INTEGER, kind TEXT, payload TEXT);
CREATE TABLE usage (                -- one row per agent ('' owner) and per subagent (§18)
  agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  owner TEXT NOT NULL,                -- '' = the agent, else the subagent id
  path TEXT, read_to INTEGER, last_id TEXT, last TEXT, -- where its transcript was read to
  input_tokens INTEGER, output_tokens INTEGER, cache_read_tokens INTEGER, cache_write_tokens INTEGER,
  share_5h REAL, share_week REAL,     -- its estimated % of each window
  warned INTEGER,
  PRIMARY KEY (agent_id, owner)
);
CREATE TABLE account_quota (pool TEXT, bucket TEXT, ts INTEGER, used_pct REAL, resets_at INTEGER); -- bucket = 5h | week
CREATE TABLE quota_read (pool TEXT, bucket TEXT, at INTEGER, minutes INTEGER, PRIMARY KEY (pool, bucket)); -- when the provider last said it; minutes: how long it lasts, 0 = as usual
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL); -- changes made in the app (ADR 0009)
CREATE TABLE phones (endpoint TEXT PRIMARY KEY, key TEXT, auth TEXT, device TEXT, name TEXT, created INTEGER,
  paired_device TEXT);                -- push (ADR 0014); paired_device = who registered it (ADR 0019)
CREATE TABLE devices (id TEXT PRIMARY KEY, name TEXT, token_hash TEXT UNIQUE, created INTEGER, last_used INTEGER);
                                    -- paired devices (S2, ADR 0019): a SHA-256 of the token, never the token
CREATE TABLE blueprints (id TEXT PRIMARY KEY, name TEXT, team TEXT, created_at INTEGER, updated_at INTEGER);
                                    -- saved team architectures (§9.7, ADR 0025): team JSON, no goal or project
```

Retention: ended sessions (with their agents, subagents, events, usage) after `sessions.retention_days` (30); `events` and `account_quota` 30 days.

### 10.3 Project state in the repo (`.tofu/`, synced with git)

```
.tofu/
├── project.toml          # name, default_agent, requires = ["adobe"] (device tags)
├── roadmap.md            # milestones (## headings + checklist)
├── cards/
│   └── <ulid>.md         # one card per file (fewer merge conflicts across devices)
├── sessions/
│   └── <ulid>.md         # handoff summaries written at session end (optional)
├── layout.json           # sessions and their agents (title, kind, worktree; never tasks) for tofu restore --start
└── worktrees/<name>/     # agents' worktrees (§18); never synced: listed in .git/info/exclude
```

Card file:

```markdown
---
id: 01JF...
title: Add PDF viewer
status: todo            # todo | doing | review | done
milestone: v0.2
session: 01JF...        # optional link
device: pc              # optional
branch: tofu/pdf-viewer # optional
base: 3f2a...           # commit of the claimer's checkout (ADR 0047)
created: 2026-12-13
---
Free-form notes, acceptance criteria, links.
```

---

## 11. API

Base: `http://127.0.0.1:47800/api/v1` (remote: `https://<host>.<tailnet>.ts.net/api/v1`). JSON everywhere. Errors: `{"error":{"code":"...","message":"..."}}`.

### 11.1 REST

| Method & path | Purpose |
|---|---|
| `GET /device` | name, os, version, tags, agents installed (+versions), MCP server names, power/battery, online peers seen |
| `GET /peers` | the owner's other machines on Tailscale: `{peers: [{name, url, os, online, tofu}]}`; `tofu` = a daemon answers there (S16) |
| `POST /stop` | ends the daemon, for `tofu stop` and the installer. Only from this device; agents keep running |
| `GET /settings` · `PATCH /settings` | `{notify: {on, url, topic, details, idle_after_minutes}, power: {keep_awake, release_after_minutes}, budget: {warn_pct, stop_pct, sub_warn_pct, account_week_stop_pct}, status}`; PATCH takes `on`, `url`, `topic` ("" = new one), `details`, `keep_awake`, `budget` (ADR 0009, ADR 0012) |
| `POST /notify/test` | sends a test notification; 502 if the server refuses |
| `GET /phones` · `POST /phones` · `DELETE /phones/{id}` | phones with the Tofu app that get notifications by push (ADR 0014). POST `{endpoint, key, auth, device, name, test}`: an https endpoint and the RFC 8291 keys; `device` is how the phone knows this daemon; `test` sends one at once. GET lists `{id, name}` only. A phone is forgotten when the paired device that registered it is revoked |
| `POST /pair/codes` | `{code, expires}`: a one-time pairing code (S4, ADR 0019) |
| `POST /pair/redeem` | `{code, name}` → `{token, device, name}`. **No token**: the code is the credential. 403 `bad_code` (wrong, used or expired), 429 `too_many` |
| `GET /devices` · `PATCH /devices/{id}` `{name}` · `DELETE /devices/{id}` | paired devices `{id, name, created, last_used, current}` (never a token) · rename · revoke. `self` = the asking device |
| `GET /projects` · `POST /projects` `{root, slug?}` · `DELETE /projects/{p}` | registered projects; delete refuses builtin/config projects and projects with live sessions; never touches files |
| `PATCH /projects/{p}` `{archived}` | archive or bring back a project (any source, Scratch included) → the project; 400 without `archived` |
| `POST /projects` `{parent, name, git?}` | new project: creates folder `name` inside `parent` (which must be inside the user's home, ADR 0006), optional `git init`, registers it |
| `GET /fs/dirs?path=` | folder picker (ADR 0006): sub-folder **names** of `~/path` only, never files; hidden folders and AppData skipped |
| `GET /sessions?project=&all=1` | sessions with their agents (live only unless `all=1`) |
| `POST /sessions` | `{project, title?, agent?, model?, effort?, mode?, task?, team?, limits?}` → session (+ first agent if given, or the team's orchestrator; if it fails to start, the error and no session) |
| `GET /blueprints` · `POST /blueprints` · `PUT /blueprints/{id}` · `DELETE /blueprints/{id}` | this device's team blueprints (§9.7): list; `{name, team}` → blueprint (201 new, 200 replaced); 400 for a team of the wrong shape |
| `GET /projects/{p}/blueprints` · `POST /projects/{p}/blueprints` | the project's blueprints in `.tofu/blueprints`; `{name, team, replace?}` writes `<slug>.json` (409 if it exists and `replace` is not set) |
| `GET /sessions/{s}/history`, `GET …/agents/{a}/history` | `{tasks, conversations}`: what was done, newest first, with the answers (ADR 0054) |
| `POST /sessions/{s}/handoffs/{h}/verify` | runs the project's checks where a finished task was done; returns the handoff (ADR 0054) |
| `POST /sessions/{s}/handoffs/{h}` | `{approve, text?}`: send a handoff waiting for approval (maybe edited) or refuse it (§9.7) |
| `GET /models/{kind}` | `{models: [{id, name, base?, effort?}]}`: what an agent kind can start with (Claude's aliases; `agy models`, cached for an hour). `base` and `effort` mark a model that is one effort of another (§9.3) |
| `GET /sessions/{s}` · `PATCH /sessions/{s}` `{title?, limits?}` | detail · rename, or change its limits `{session_stop_pct?, account_week_stop_pct?}` (§18) |
| `POST /sessions/{s}/end` | kill all its agents; session becomes history, or is deleted if nothing happened in it (§10.0) |
| `POST /sessions/{s}/seen` | the user has it on screen: clears `attention` |
| `DELETE /sessions/{s}` | delete an ended session from history (409 if live) |
| `POST /sessions/{s}/agents` | `{kind, model?, effort?, mode?, task?, worktree?, warn_pct?, stop_pct?, sub_warn_pct?, stop_tokens?, stop_usd?}` → add an agent (reopens an ended session). `worktree` = a name: the agent starts in `.tofu/worktrees/<name>` on branch `tofu/<name>` |
| `GET /sessions/{s}/agents/{a}` · `DELETE …/agents/{a}` | detail (with its budget, usage and subagents, like in the session) · kill that agent's multiplexer session |
| `PATCH /sessions/{s}/agents/{a}` | `{task?, warn_pct?, stop_pct?, sub_warn_pct?, stop_tokens?, stop_usd?, default?}`: its budget, live. Raised past what it used, a stopped agent may go on |
| `POST …/agents/{a}/input` | `{text, submit: true}` → typed, line breaks included, then Enter. 409 while a dialog is open or the agent reached its budget |
| `POST …/agents/{a}/keys` | `{keys: ["Escape"]}` (allow-listed key names; only `Escape` and `C-c` once it reached its budget) |
| `GET …/agents/{a}/transcript?sub=&past=&conversation=&before=&after=&limit=&wait=` | `{items, start, end, conversation, reset, progress}` (§9.6): the latest page, the one before `before`, or what came after `after`. `wait` (s, max 25) holds the request until there is something new. `sub` = a subagent |
| `GET …/agents/{a}/transcript/image?conversation=&item=&n=&sub=` | the `n`-th image of an item (§9.6, S13) |
| `GET …/agents/{a}/prompt` | `{prompt}`: the dialog on screen `{id, title, body, multi, options[], submit?}`, or null |
| `POST …/agents/{a}/prompt` | `{id, option \| submit \| cancel, text?}` → answers it; returns the dialog that follows, if any. 409 if it changed |
| `POST …/agents/{a}/resume` | continues an ended agent's conversation (`resumable` in the agent says if it can) |
| `GET …/agents/{a}/screen?lines=200` | `capture-pane` text (fallback view) |
| `GET /projects/{p}/tree?path=` | directory listing |
| `GET /projects/{p}/file?path=` | raw bytes, `Range` support (audio/video/pdf), `ETag` |
| `PUT /projects/{p}/file?path=` | raw body, `If-Match` required → `{etag}`. 409 if it changed, 413 above 20 MB. Only files that exist, never in `.git` |
| `POST /projects/{p}/file/link?path=` | `{path}`: an address for this one file that needs no token (S15). `?download=1` saves it |
| `GET /projects/{p}/secrets?path=` | a secret file without its values: `{etag, editable, binary?, lines: [{id, kind, key?, text?, off?, empty?}]}` (S6) |
| `POST /projects/{p}/secrets/reveal?path=` `{line}` · `PATCH …/secrets?path=` | one value · `{line, value}`, `{line, remove}` or `{key, value}`. Both need `If-Match` |
| `GET/POST /projects/{p}/cards` · `GET/PUT/DELETE …/cards/{id}` | the board (§17): cards as `{id, title, status, milestone, session, device, branch, created, body, etag}`. PUT and DELETE need `If-Match` |
| `POST …/cards/{id}/start` | `{kind, worktree?, warn_pct?, stop_pct?}` → `{session, card}`: a session titled with the card, an agent with the card as its task (own worktree `tofu/<slug>` if asked), the card moves to `doing` |
| `GET/PUT /projects/{p}/roadmap` | `{text, etag, milestones: [{title, items: [{text, done}]}]}`; PUT `{text}` with `If-Match` ("" when there is no file) |
| `GET /projects/{p}/worktrees` · `POST …` `{name}` · `DELETE …/{name}?force=1` | Tofu's worktrees (`.tofu/worktrees/`) · add · remove (409 while a live agent works there; `force` drops changes) |
| `POST /usage/refresh` | Reads Antigravity's windows again (at most once a minute), then answers like `GET /usage`; `409` if agy didn't say them (ADR 0046) |
| `GET /usage?project=` | `{windows, running, past, budget}`: account windows, running tasks with their share, tasks of the last 30 days (§18) |
| `GET /extensions` | `{agents, items: [{agent, type, name, description, managed?, local, hash}]}`: skills, MCP servers and plugins of the agents installed here (§19.1). `hash` compares copies across devices |
| `GET /extensions/{agent}/{type}/{name}` | export one item: a skill's files, an MCP server with the **names** of its env variables and headers, a plugin's id and marketplace. 403 if kept on this device or synced by the agent |
| `PUT /extensions/{agent}/{type}/{name}` | `{…export, values?, replace?}` → installs it here (409 if there and not `replace`). Body up to 8 MB |
| `PUT /extensions/{agent}/{type}/{name}/local` | `{local}`: keep it on this device only |
| `POST /internal/hook/{agent}` · `POST /internal/statusline/{agent}` | **loopback only**, at the root (`TOFU_API/internal/…`), no token. Headers `X-Tofu-Agent` (omitted by statuslines outside Tofu, §18), `X-Tofu-Time`. Answers before processing (S7) |
| `GET /internal/team` · `POST /internal/team/ask` `{to, text}` · `GET /internal/team/wait?id=&timeout=` · `POST /internal/team/stop` `{agent}` | **loopback only**, headers `X-Tofu-Agent` and `X-Tofu-Key` (the agent's `TOFU_TEAM_KEY`): `tofu team` (§9.7) |
| `GET /internal/usage` | **loopback only**, header `X-Tofu-Agent`: the `/usage` report plus `self`, the asking agent's task. For `tofu usage` inside an agent |

### 11.2 WebSockets

- WebSocket auth: subprotocols `tofu` + `tofu.token.<token>` (server selects `tofu`; same-origin enforced). ADR 0003.
- `GET /sessions/{s}/agents/{a}/pty?cols=&rows=` → PTY bridge. Server→client: **binary** frames (raw terminal bytes). Client→server: text JSON `{"t":"in","d":"..."}` or `{"t":"resize","cols":120,"rows":40}`. One attach client per WS; closing the WS kills only the attach client, never the agent.
- `GET /events` → JSON stream. First `snapshot {sessions}`, then `session.created|updated|ended {session}` with the whole session and
  `session.deleted {id}`; a client that falls behind is disconnected and resyncs by reconnecting. Every 25 s a `{"type":"ping"}`, besides the
  WebSocket ping, which scripts can't see: a client whose stream stays silent for 65 s takes the device as gone and reconnects (§13.3). Later phases add `usage.updated`,
  `device.updated`, `limit.hit`. Clients ignore types they don't know. Clients send `{"type":"active"}` at most every 20 s while the user is doing
  something (§14), and `{"type":"watch","project","paths"}` with the files and folders on screen: the daemon answers that client with
  `file.changed {project, path}` (§16).

---

## 12. Auth and security

- **S1.** Daemon binds **127.0.0.1 only**. Remote access exclusively through `tailscale serve --bg 47800`.
- **S2.** **Token on every request.** `Authorization: Bearer <token>` required for all non-internal endpoints, including loopback (agents and
  other local processes can reach loopback). Two exceptions: file links (S15) and redeeming a pairing code (S4). Two kinds of token (ADR 0019):
  - **This computer's own**, a random 256-bit token in `%APPDATA%\tofu\token` (mode 0600 / user-only ACL), for the CLI and the desktop app.
    It works only for requests that did not come through a proxy (S3); from afar it gets 401 `pair_again`.
  - **A paired device's**, 256 random bits from a pairing code; the daemon keeps only its SHA-256 hash (`devices` table). It works from here
    and from afar, until revoked.
  Open WebSockets (`/pty`, `/events`) check their token every 2 s and close (1008) once it stops working, e.g. after `tofu token rotate`
  in another process or revoking a device; closing never stops an agent (ADR 0018).
- **S3.** Remote requests additionally require `Tailscale-User-Login` == `config.owner_login` (ADR 0016). A request is remote when it came through a proxy:
  it carries `Forwarded`, an `X-Forwarded-*` or any `Tailscale-*` header (the daemon binds loopback, so serve connects from loopback too). A remote
  request without `Tailscale-User-Login` is refused with 403: serve sets no identity headers for tagged devices, and Funnel requests carry none, so
  the token alone is never enough from afar. (Serve strips spoofed identity headers from incoming tailnet traffic.) The owner without a token gets
  401, which `GET /peers` relies on (S16). If `owner_login` is unset, the daemon uses the login this device is signed in to Tailscale with
  (`tailscale status --json`); with neither, every remote request is refused.
- **S4.** **Pairing** (ADR 0019). `tofu pair` and Settings → Pair another device show a link + QR
  `https://pc.<tailnet>.ts.net/#code=<code>&name=<device>`: a one-time code (128 bits, 5 minutes, gone on first use, kept hashed in memory
  only), in the fragment, so it never reaches a server or log. Any paired client may make one. The new device redeems it
  (`POST /pair/redeem`, no token, behind S3, refused for origins CORS doesn't allow, 429 after 10 wrong codes in a minute) for a token of its
  own and stores `{name, url, token}`. The Android app (ADR 0014) reads the same QR code with its camera, or takes the link pasted. Browsers and
  the desktop app keep it in `localStorage`; the Android app keeps it encrypted behind the fingerprint or PIN (S17). Settings lists each
  computer's paired devices; revoking one ends its token, sockets, file links and phone notifications, and no other device's. Forgetting a
  computer revokes this device there. This computer's own token can be rotated (`tofu token rotate`).
- **S5.** File API paths are resolved and MUST stay inside a registered project root (reject `..`, symlinks escaping root, UNC paths).
  **One exception (ADR 0006):** the folder picker (`GET /fs/dirs`, `POST /projects {parent,…}`) works inside the user's home
  folder. It lists folder names only (never files or contents), skips and refuses hidden folders (dot-names, Windows
  hidden/system, AppData), and follows links only if they stay inside home.
- **S6.** Secrets: files matching `.env*`, `*.pem`, `*.key` open with values masked; they are revealed, copied and (`.env*` only) changed one at a time, and never leave the daemon
  otherwise (§16, ADR 0010).
- **S7.** `/internal/*` accepts loopback only, and refuses requests that came through a proxy (S3) or carry `Origin` (serve and
  web pages also reach loopback). Payloads are not stored: `events` keeps only state names.
- **S8.** No agent credential files are ever read (`~/.claude/.credentials*`, `~/.gemini/**/oauth*`, etc. are on a deny list for the file API too).
- **S10.** **CORS** (ADR 0005): the API answers cross-origin requests only from allowed origins: the daemon's own,
  `https://*.ts.net`, `http://127.0.0.1:*`/`http://localhost:*` (dev), the desktop app's `http://tauri.localhost`, plus `config.cors_origins`. No cookies are used, so
  CORS never carries credentials; every call still needs the bearer token. WebSocket `OriginPatterns` use the same list.
- **S9.** The desktop app's page has a CSP: scripts only from the app itself, connections only to `http(s)/ws(s)` on `127.0.0.1` and `*.ts.net`. It can call
  only the app's own few commands. Links open in the browser; the window itself never leaves the page (ADR 0011). The page the daemon serves has
  the same CSP without Tauri's sources, plus `frame-ancestors 'none'` and the `config.cors_origins`; file links and images keep their `sandbox`
  policy (ADR 0018).
- **S11.** **Extension sharing** (Phase 9, §19.1). A skill, plugin or MCP server can run code, so installing one is like installing a program:
  it happens only after the user confirms it on a screen that shows what will change, never automatically. It needs a second exception to S5,
  limited to the agents' skill folders (ADR 0013, AGENTS.md rule 5): Tofu writes `~/.claude/skills/<name>/` and `~/.gemini/config/skills/<name>/` only,
  moving what it replaces to its own backups. MCP servers and plugins are installed with the agents' own commands; their config files are only read.

- **S12.** **Transcripts.** Clients never name a file: they ask for an agent's or subagent's conversation. Its path comes from the agent's own reports,
  and is read only if it is a regular `.jsonl` file below `~/.claude/projects` (or `$CLAUDE_CONFIG_DIR/projects`) or agy's `brain/` folder.
  The web client treats agents' markdown as untrusted: HTML is shown as text, only `http(s)`/`mailto` links open, and images aren't loaded.
- **S14.** **What leaves the device.** Only notifications, only after the user turns them on, and only to the ntfy server they chose (§14). The topic is
  a secret: shown in Settings, never logged. The apps also ask GitHub for the newest release (ADR 0015, ADR 0020), sending nothing about the user.
- **S13.** **Images of a conversation** are named by item and position, never by path. agy's are files whose path is in the transcript: one is read only
  if it is a regular file inside that conversation's own folder (no links out of it, no network paths). Whatever the source, the bytes must be a
  PNG, JPEG, GIF or WebP; they are served with that type, `nosniff` and a `sandbox` CSP.
- **S15.** **File links** (ADR 0010). Players and downloads can't send the token, so the daemon gives them a random address for one file. It dies an
  hour after its last use, with the token that made it (rotated, or its device revoked), and with the daemon. S2, S3, S5 and S8 are checked on
  every use, and secret files never get one.
- **S17.** **The phone's lock** (ADR 0017). The Android app keeps the paired devices in a file encrypted with a key from Android Keystore that opens
  only with the fingerprint or the phone's PIN (on every use on Android 11+, for 15 s after an unlock before). It asks at start and after 2 minutes
  in the background; while locked the page holds no token, closes every socket and shows only the lock screen. The pairing code needs the
  fingerprint or PIN again. No screen lock: nothing is stored. The app's data is never backed up or transferred (`allowBackup="false"`, backup and
  data-extraction rules), and its window is `FLAG_SECURE`.
- **S16.** **Looking for other devices** (`GET /peers`): only machines of the same Tailscale login, not shared or tagged ones. The daemon asks them without any
  token and follows no redirects. Pairing always needs the other device's link.

---

## 13. Frontend

### 13.0 Visual direction
- **Clean and minimal, with character.** No cards everywhere, no labels or helper text everywhere. Content and terminals get the space;
  chrome stays quiet. Prefer whitespace, alignment and subtle dividers to boxes and borders. The character comes from the logo:
  cream paper, white "tofu" surfaces, warm-grey shading and ink outlines. Floating surfaces (sheets, menus) are white with a 2px
  ink outline; selections are outlined pills. The accent is the ink itself; blue only marks "working".
- **Controls say what they do.** An action used all the time shows its name; an icon alone is only for the obvious (search, close, back, copy, "…").
  Everything else goes in one menu, where each option has a name and, if needed, a few words on what it does. One control per action
  on a screen, and plain words instead of internal names ("Mark as done", not "Settle").
- **Type:** Nunito (rounded, self-hosted, OFL) for the UI; a monospace font for terminals and paths.
- **References:** Rex (Superlogical's terminal for coding agents) for layout and density; the Claude app for typography,
  calm surfaces and softness.
- **Light mode:** cream / warm off-white surfaces. **Dark mode:** neutral greys (not pure black, not blue-tinted).
- **Logo:** a white cat shaped like a tofu cube, line art with ink outlines (`docs/brand/tofu-cat.png`, the user's artwork).
  Used for the app icon and favicon.
- **Expressions** (`docs/brand/expressions/`, the user's artwork) carry state instead of words. Each has one meaning:
  happy = success (created, added) · sleepy = nothing running, session ended · surprised = an agent needs you, a load failed ·
  grumpy = error, sign-in or limit trouble, device unreachable, secret file · wink = paired / welcome ·
  walking = agents working · running = loading · stretch = connecting · loaf = all quiet.
  Each mood shows the user's own drawing for it (`web/public/cats/<mood>.webp`); SVG adds only what moves (`Cat.svelte`).
  Where the eyes are round dots they are taken out of the picture and drawn as SVG ellipses fitted to the same pixels, so
  they blink on their own beat and, on big cats, follow the pointer. The whole cat breathes and lands each new mood with a
  small squash; happy bounces, surprised hops, grumpy huffs, sleepy lets out z's. Walking and running play the user's
  six-frame cycles (`docs/brand/cycles.png`, cut into `web/public/cats/*-cycle.webp`). With reduced motion it stays still.
  The home cat (and the top of the phone's session list) shows the most urgent state across all devices; small toasts
  confirm actions; the tab title and favicon show how many agents need you.

### 13.1 Views
- **Panel widths:** the sidebar and the side panels (project list, file tree, session files, step details, progress) can be
  made wider or narrower by dragging their edge, or with the arrow keys on it; a double-click (or Home) goes back to the
  usual width. Each device remembers its own widths. Narrow screens have no edges to drag.
- **Devices bar:** all known daemons, online/offline, attention counts.
- **Projects:** folders on each device; versioned (git remote) or unversioned, with how many sessions run in each. **New project** (name +
  location + optional `git init`) or **existing folder**, both chosen with a folder picker that browses the device's home folder (ADR 0006);
  any path can also be pasted. In the desktop app, for this computer, **Choose a folder…** opens the system's own picker (ADR 0026).
  Whether a project is a git repository is checked again whenever its `.git` appears or goes (a `git init` after adding it turns
  worktrees on). Clone comes later. A project opens on its **Sessions** (New session, what runs, then its history 20 at a
  time), beside **Files** and **Board** (`#/p/<device>/<project>[/files|/board]`). Archive / bring back on each row; archived projects fold
  under "Archived · N" at the bottom.
- **Sidebar (sessions list):** what **runs**, grouped by project (only projects with a running session; the project's name opens it in
  Projects, its **+** opens New session with that device and project chosen; the device's name when there are several). Below, **History**:
  ended sessions, newest first, 15 at a time ("Show N more"), each with its project; archived projects' history is left out. Per session:
  title, agent kinds (blue while working), state and attention dot, age.
- **Dialogs:** confirmations and short questions (stop an agent, end a session, remove a project or device, rename) are Tofu's own dialog,
  never the browser's: the cat, a title, a line of detail, Cancel and the action (red when it destroys something); Enter confirms, Esc cancels;
  a bottom sheet on phones.
- **Session view (desktop, default = reader):** its agents as **tabs**, like a browser: one tab per agent (kind icon, name, state dot; a tab
  whose agent needs input is tinted amber and says so), only the selected agent shown, **+** (add agent, resume) at the end of the strip, × on a
  tab stops that agent. The selected tab is remembered per session on each device. Alt+1…9 picks a tab (9 = the last) and Ctrl+Tab /
  Ctrl+Shift+Tab step through them (browsers keep Ctrl+Tab; the desktop app gets it), also from inside a terminal; arrow keys, Home and End
  move along the strip. The strip also holds the shown agent's worktree, its model and effort (what its statusline reports, else what it
  was started with), context meter ("Context ▬ 29% 58k/200k", amber past 60 %, red past 85 %; on a phone the bar and the percentage; a click opens
  **Clear context**, which types the agent's own `/clear` after a confirmation, only while it is idle; the Team panel has one per agent too.
  A subagent can't be cleared by itself: its context lives in its agent's process),
  budget meter and its chat/terminal switch (kept per agent). In an orchestra, tabs are named by role and a **Team** panel above
  the strip shows the org chart as a live graph (an indented list on a phone) with each role's agents, a role flagged **asks you**
  when one of its agents needs the user (a tap opens that tab, where the question is answered) or **to approve**, the subagents at
  work in the team's agents (a tap opens one), the tasks handed out and their state, and the handoffs waiting for approval
  (lead → role, Send / Edit / Don't send, and the role's brief a new agent gets first); on a phone it starts folded and its head
  says what waits.
  While an agent works its latest calls stay visible, and fold when it goes on. With room for it (≥ 940 px), the goal and steps have a
  column of their own, and a call opens its diff, output or image there instead of below. Esc closes it, or stops the agent;
  above the agent's chat, a **Subagents** line ("2 running · 1 done") that opens (by itself while one runs) into one row per subagent: type,
  task, a context bar and its tokens; a row opens into its task, status and time, context, tokens (in, out, cache read, cache write), its
  share of the 5-hour window and a button to read its conversation; side panel: usage, card, files.
- **Goal and steps** are always in sight: the column above, or a line on top of the chat that opens. **Images** show as thumbnails even when the
  calls around them are folded; a tap opens them at full size.
- An agent that never reports (no `tofu integrate`) gets a hint and a button to its terminal after 20 s.
- **Session view (phone, default = reader):** the same tab strip, where only the shown tab has its name; chat-style messages from the transcript; what happens between messages folded into one line
  ("Read 5 files, ran 3 commands"), each call opening to its command, diff or output; the agent's question replaces the message box, with its
  options as buttons; send / stop button; a button to switch to the terminal.
- **Ended sessions** keep their conversation readable, with **Resume**.
- **Files:** tree + viewer (md, pdf, image, audio waveform, video, text/code, secrets) + CodeMirror editor (§16).
- **Board:** kanban per project (todo/doing/review/done) + roadmap; "start session from card".
- **Usage:** account windows, running tasks with their share, past tasks, default budget (§18). Each agent's header has its budget meter.
- **Extensions** (Phase 9, §19.1): skills, plugins and MCP servers as rows, device + agent as columns; pick what to share and where.
- **Settings:** daemons, pairing, ntfy, integrations status (`tofu doctor` output).

### 13.2 Phone requirements
- Extra key row: Esc, Tab, Ctrl, ↑ ↓ ← →, `|`, `/`, `~`.
- Reconnect all sockets on `visibilitychange` → visible; show "reconnecting" state.
- Reader view MUST work without the terminal; terminal uses the canvas/DOM renderer if WebGL fails.
- `visualViewport` handling so the keyboard never covers the input.

### 13.3 Multi-daemon client (ADR 0005)
- Client keeps a list of daemons `{name, url, token}` in local storage. From Phase 2 the **browser** app does this too:
  the daemon that served the page is added automatically; others are added by pairing link. From Phase 7 the desktop
  app adds its own device by itself, and Settings lists the user's other computers that run Tofu (`GET /peers`), to be paired with their link.
- "New session" starts with a **device picker** (online paired devices, with tags), then that device's projects, then **Solo** or
  **Orchestra**. Solo: one or more agents, each with its model, effort and (agy) permissions, and an optional first message.
  Orchestra: an org chart from a template (Claude leads and Neon builds; architect, designer and workers; Neon leads and Opus
  reviews) or a blueprint (this device's, or the project's), drawn as a graph: cards drag to a place, the dot under a card drags
  onto another to make it a report, **Tidy** lays it out as a tree (an indented list on a phone). The selected role's details:
  agent, model, effort, reports to, at once, what it does, instructions, may use subagents, and the brief a new agent of it gets.
  **Plan first**, the choice for tasks to Claude agents (Ask me first / Automatic, with a warning), the goal (optional), and the
  brief the orchestrator gets. **Save as blueprint**, save changes, rename, delete, and put it in the project. Add agent has the same model and effort pickers. The session runs on the chosen device; any
  client can open it.
- The client follows each daemon's `/events` and polls `/sessions` every 3 s only while that stream is down; the store merges by `(device, sessionId)`.
- **A device that doesn't answer** (off, asleep, off the network): its stream goes silent or closes, polling fails within 8 s, and its live
  sessions say "Can't reach <device>" with when it was last heard from, instead of their last state (grey dashed dots, no working cat). Nothing
  can stop its agents meanwhile, and the client says so. It offers **Try again**, **End when back** (kept in that client, a week at most: when
  the device answers again the client ends those sessions still live) and **Hide here** (until the device reports the session again).
- Cross-device calls go straight from the browser to each daemon (CORS, §12 S10).

### 13.4 Desktop app (Phase 7, ADR 0011)
- Tauri 2 with the bundled web client. One installer per user with the daemon inside (`scripts/build-app.sh`), in `%LOCALAPPDATA%\Programs\Tofu`.
- On opening it runs `tofu start --json`, which starts the daemon if needed, and shows why if it can't (e.g. psmux missing).
- Closing the window leaves it in the tray; Quit ends the app, never the daemon or the agents. A second copy shows the first.
- Settings → This app: notifications on this computer, and opening at sign-in (in the tray).
- **Updates (ADR 0015):** the app installs new versions from the GitHub releases of `krilinxito/tofu`, signed with a key that stays on the user's
  computer. It looks 15 s after opening and every 6 hours, says so in a toast, and Settings → This app shows the version with **Update and restart**
  (or **Check now**). `scripts/release.sh` publishes the version in `tauri.conf.json`. Agents keep running through an update.

### 13.5 Android app updates (ADR 0020)
- Releases carry the signed APK (`Tofu_<version>_android.apk`). The app reads GitHub's newest release 15 s after opening, every 6 hours and on
  **Check now** (Settings → This phone); with a newer one, a toast and a **Download** button that opens it in the browser. Android installs it
  over the app only if it is signed with the same key, keeping the paired devices. No install permission: the browser asks for its own, once.

---

## 14. Notifications (Phase 4, ADR 0009)

- **Off by default**; turned on per device in Settings, which makes a random topic and helps subscribing the phone.
- Trigger: `needs_input`, `error`, `auth_required` or `over_limit` lasting 3 s, or a finished turn the user hasn't seen that took
  N min or more (`idle_after_minutes`, default 3). `needs_input` doesn't interrupt the count.
- Transport: JSON `POST` to the server (`https://ntfy.sh` or self-hosted without login): `title`, `message`, `priority` (4; finished = 3), `tags`,
  `sequence_id` (a hash of the session), `click`.
- **Content:** which agent and what happened. Session name, project, device and the link only with "Show session names". Never conversation text.
- An approval is told once, recognized by its own id whatever the agent that asked does next; one question less isn't news (ADR 0053).
- One per session, at most one every 60 s: a new one replaces the last. It is cleared from the phone when nothing in the session is waiting.
- Quiet while the user is using Tofu on any device (activity in the last 60 s); questions and finished turns are told when they leave.
- A failed delivery is retried after 30 s and shown in Settings.

### 14.1 On the desktop (Phase 7, ADR 0011)
- The app turns the sessions of all paired devices into Windows notifications: `needs_input`, `error`, `auth_required` or `over_limit` lasting 3 s, and
  finished turns of 30 s or more. Not while Tofu is the window in front. One per session, cleared when nothing in it is waiting; a click opens the session.
- On by default; names are shown, because nothing leaves the computer. Independent of the phone's.

---

### 14.2 On the phone (Phase 10, ADR 0014)
- The Android app registers with UnifiedPush (the ntfy app delivers) when the user turns on Settings → This phone, and gives every paired
  daemon its endpoint. The daemon sends there what it decides above, encrypted for that phone (RFC 8291, `aes128gcm`), naming the session,
  project and device, since only the phone can read it. Clearing works the same way.
- The app shows them as Tofu, with the cat's face for what happened (needs you, error, budget, finished). A tap or the Open
  button opens the session; Ignore only dismisses it (the next event brings a new one).
- On Xiaomi phones ntfy, Tofu and Tailscale need Autostart and no battery restrictions; Private DNS must be off for `*.ts.net` names.

## 15. Devices

### 15.1 Device info
`config.device`: `name` (e.g. `pc`, `laptop`), `tags` (e.g. `["adobe","gpu"]`). Daemon adds OS, agent versions, MCP server names (Claude: `~/.claude.json` + project `.mcp.json`; agy: `~/.gemini/config/mcp_config.json`), battery/AC (laptop).

### 15.2 Placement hints
`.tofu/project.toml` MAY declare `requires = ["adobe"]`. "New session" suggests matching devices and warns if none is online.

### 15.3 Keep-awake
- While ≥ 1 agent is `working` or `needs_input`: hold the inhibitor. Release 2 min after all are idle/ended, or when the daemon stops. The screen
  may turn off. Can be turned off in Settings.
- Windows: `SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED)` from a dedicated thread. Linux: `systemd-inhibit --what=sleep:idle … sleep infinity` child. macOS: `caffeinate -i -w <pid>`. (Linux and macOS: compiled, not yet tried on a real device.)
- Lid close: document Windows power settings ("When I close the lid: Do nothing") for the laptop-as-host mode; Tofu doesn't change OS settings.
- Optional (P2): Wake-on-LAN for the PC via another device on the home network.

---

## 16. Files and editor

Decisions in ADR 0010.

- **Tree:** `GET /projects/{p}/tree?path=<rel>` lists one level (`name, path, type, size, mtime`), without `.git`, `node_modules`, `.venv`, `dist`
  and `target` unless asked. Paths are relative with `/`; the path guard (S5, S8) runs on every call.
- **Watching:** the client names the folders and files on screen (§11.2). The daemon looks at those once a second. A new screenshot appears by itself,
  and an open file shows its new version.
- **Viewers**, by extension: image (fit / real size), PDF (pdf.js: pages are drawn as they come near the screen, zoom; above 20 MB only the parts shown
  are read), audio (waveform up to 30 MB, or 80 MB for wav and flac; longer ones play without it), video (the browser's player), Markdown (page or
  source, with the project's own images and links), and any other text up to 2 MB. The rest can be downloaded.
- **Editor:** CodeMirror 6, after tapping Edit. A save carries the ETag that was read; if the file changed meanwhile the user picks "Keep mine" or "Use
  theirs". Files keep their line endings and byte order mark. Not editable: files that aren't UTF-8, read-only ones, and what's inside `.git`.
- **Secrets** (S6): names, with each value behind dots. Show (30 s), copy, change, remove and add, one at a time.

---

## 17. Board and roadmap

- Source of truth: `.tofu/cards/*.md` and `.tofu/roadmap.md` (§10.3). Daemon parses on change; UI writes back the same files.
- One file per card (fewer merge conflicts across devices); writes go through a temp file and need the card's ETag. Unknown front-matter keys are
  kept. Ids are ULIDs; paths are checked like any file path (S5), and a `.tofu/cards` that links out of the project is refused.
- The Board tab of a project: four columns (drag a card on the desktop), milestone filter, roadmap with progress per milestone, edited as text.
- "Start session from card": a session titled with the card, an agent of the chosen kind with title + notes as its task (typed in once it is
  ready, §18), optionally in its own worktree `tofu/<card-slug>`, with a budget; card → `doing` with `session`, `device`, `branch`.
- **P2:** a small Tofu MCP server (`tofu mcp`) exposing `board.get_card`, `board.update_status`, `board.add_note` so agents can update their own card. MCP is an allowed extension point for both agents (§20).

---

## 18. Usage and budgets (Phase 8, ADR 0012)

The user is on subscriptions, so the unit is the account's own: **the 5-hour window and the week**, in %. Dollars are not used.

- **Account windows:** Claude's statusline `rate_limits.five_hour` / `seven_day` (`used_percentage`, `resets_at`); agy's `quota.<group>-5h` /
  `-weekly` (`1 - remaining_fraction`, `reset_time`). One pool per window family: `claude`, `agy-gemini`, `agy-3p` (an agy model is `gemini` or not).
  Each reading is stored in `account_quota`.
- **Old readings (ADR 0046):** a window renewed after its last reading is `unknown`: the 0 Tofu keeps for it is a guess, so Usage and `tofu usage`
  say there is no recent data. Opening Usage, or its Refresh button, reads Antigravity again. Claude's windows wait for its next answer in a terminal.
- **Tokens:** read from the transcripts, incrementally, the agent's and each subagent's (Claude `message.usage`, the last line of a `message.id`
  wins; agy `input_tokens`, `cache_read_tokens`, `output_tokens` per step). Only files inside the agents' own transcript folders.
- **Share (an estimate):** each rise of a window is split among the agents and subagents of that pool that worked since the last reading, by
  weighted tokens (input + 1.25 × cache write + 0.1 × cache read + 5 × output). A reset (later `resets_at`) starts the window from 0. A lower
  reading in the same window is stale (an idle session repeats the last numbers it heard) and is ignored: taken as the base, it made the next
  real reading look like a big rise. With one agent running, its share is exact. ACP Antigravity turns report tokens only at their end, so until
  then they count by the time they worked (ADR 0043). A Claude reading within a minute of an agent's first work, after 5 minutes without any in
  Tofu, counts at most 1 point as Tofu's: the rest was used elsewhere (ADR 0048).
- **Sessions outside Tofu:** agents started outside Tofu (e.g. in the user's own terminal) still run the integrated `tofu statusline`, which posts
  to the local daemon without `X-Tofu-Agent`. The daemon records only the account window percentages and reads only token counts from their
  transcripts (still restricted to the agents' own transcript folders, S12) so their work takes its share of any rise instead of charging Tofu's
  agents; nothing else about those sessions is stored. The agent's limits panel shows what is left of the account's 5-hour window and week, and who
  used it: this agent, Tofu's others, and the rest. Codex reports its account's windows with
  their length, which depends on the plan (the free one: a day), and the panel calls them by it (ADR 0052). OpenCode, and Codex with an API key,
  report no quota: the panel shows their tokens, and OpenCode's cost, instead.
- **Context window** (ADR 0023): how full it was at the last call, the tokens that call read (input + cache read + cache write) against the
  window size the statusline reports (`context_window.context_window_size`, both agents). Shown per agent and per subagent. Before a
  report, and for subagents (which may run on another model), the size is the agent's usual one (Claude 200k, agy 1M) or the agent's
  reported one, marked as a guess (`~`); a call larger than that means a long-context model, so the size becomes at least 1M.
- **Budget per task**, in % of the 5-hour window: `warn_pct` (default 15), `stop_pct` (30), `sub_warn_pct` (5, per subagent). Defaults in Settings
  (`[budget]` in config). Changed live from the agent's meter or with `PATCH …/agents/{a}`; 0 turns one off.
  - **Warn:** `alert` set, notification once, cleared when the user opens the session.
  - **Stop:** `Escape` sent once, `stopped`, state `over_limit`; Tofu refuses input (except Escape and C-c) until the budget is raised. (The user can
    still type in the terminal; Tofu is a guard rail, not a jail.)
  - **Whole-account stop** (`account_stop_pct`, ADR 0043): stops the agent once the account used that much of the 5-hour window, whoever used it.
    By default the session's Factory cap for its provider (then the default `stop_pct` doesn't apply); 0 elsewhere.
  - **Session limit** (`session_stop_pct`, ADR 0048): stops a session's agents of a subscription once their shares of the 5 hours, ended agents
    included, add up to it. **Weekly cap** (`account_week_stop_pct`): stops agents once the account used that much of its week, whoever used it;
    per session, with a device default (0 = off). Both are in `sessions.limits`.
  - **Limits in tokens and dollars** (`stop_tokens`, `stop_usd`, ADR 0051): for agents that report no quota, per agent, 0 or empty = off. Checked when
    a turn ends, which is when those agents say what they used, so a turn can go past them. Dollars are the ones OpenCode reports.
  - **Subagents only warn:** stopping one would need a decision hook (§20, AGENTS.md rule 2).
- **Parallel work:** "Add agent" takes a task (typed in once the agent is ready), an optional worktree and a budget, so a job can be split into
  agents that can each be stopped. A worktree is `.tofu/worktrees/<name>` on branch `tofu/<name>` (`[a-z0-9-]`, ≤ 40), listed in
  `.git/info/exclude`; removing one is refused while an agent works there.
- **`tofu usage [--json]`:** what is left, the asking agent's own share and budget, what similar tasks cost. Read-only; an agent runs it only if
  the user asks it to. Nothing is injected into agents.

---

## 19. Cross-device restore

| Data | Sync |
|---|---|
| Code, `.tofu/`, `AGENTS.md`/`CLAUDE.md`, project skills | git |
| User-level skills, plugins, MCP servers | Extension sharing, chosen per item (§19.1) |
| `.env` and secrets | **[OPEN]** sops+age in git vs. manual |
| Agent conversations | Stay on the host (paths are host-specific). Handoff via `.tofu/sessions/<id>.md` |
| Tofu config | `tofu config export/import` (P2) |

`tofu restore <repo-url|path> [--into DIR] [--start]`: clone (or `pull --ff-only` a folder that is there) → show the agents found → `tofu integrate`
→ register the project → warn when this device lacks a tag in `requires` → show `layout.json`, and with `--start` open its sessions and agents.
`tofu layout <project>` writes `layout.json` from the project's live sessions (title, kind, worktree; never tasks). `tofu init [path]` creates
`.tofu/` (project.toml, roadmap.md, cards/), adds `.tofu/** text eol=lf` to `.gitattributes`, excludes worktrees, and registers the project. All
three are idempotent.

### 19.1 Extension sharing (Phase 9)

The user picks which skills, plugins and MCP servers to share between their agents and devices, instead of syncing `~/.claude` or
`~/.gemini` by hand. Project-level ones already travel with git; this is for the **user-level** ones.

**How it works.** The client reads the inventory of every paired daemon, shows the differences, and copies an item by reading it from one
daemon and sending it to another (ADR 0005: daemons never talk to each other and no server is involved). Both devices must be online. Copies are
one-off and started by the user; there is no background sync [DECISION].

| Type | How it is shared |
|---|---|
| Skill | Copy its folder (≤ 200 files, 5 MB). Claude: `~/.claude/skills/<name>/` (`$CLAUDE_CONFIG_DIR/skills`). agy: `~/.gemini/config/skills/<name>/`, same `SKILL.md` format. Written to a new folder first; the one it replaces goes to `backups/skills/<agent>/` in Tofu's data folder (a copy next to it would load as a second skill). |
| MCP server | Its definition, translated between the agents' formats (`url` ↔ `serverUrl`). Values in `env` and `headers` never leave the device: only their names are sent, and the user types them on the target. The confirm screen shows the command and the address. Read: `mcpServers` of `~/.claude.json` (only that key) and agy's `mcp_config.json`. Installed with `claude mcp add-json --scope user <name> -` (definition on stdin) and `agy mcp add [--type http] [--env K=V] [--header "K: V"] <name> …`. agy has no SSE servers. |
| Plugin | Claude → Claude only: `claude plugin marketplace add <repo>` when the target lacks the marketplace, then `claude plugin install --scope user <id>`. Only marketplaces from GitHub or an https URL. agy's plugins are not shared yet. Claude's built-in plugins are not listed. |

**Rules**
- **Never shared:** logins and tokens, conversations, the rest of the agents' settings, and Tofu's own hooks and statusline (they hold a
  path that is specific to each device; `tofu integrate` installs them).
- Items the agent already syncs by itself (`~/.claude/skills/synced/<bucket>/<name>`, plugins with scope `synced`) are listed as synced and never copied or modified.
- An item can be marked **only on this device** (e.g. the Adobe MCPs, A3), so it isn't offered to others (`extensions-local.json` in the data folder).
- If the target has a different item with the same name, show the difference and ask. Replaced files are backed up first.
- Names and paths in a copied skill are checked like any file API path (S5): no `..`, no absolute paths, no links out of the folder; size limit.
- Agents that are already running may need a restart to see the change; say so.

**In the client:** Extensions (puzzle icon): one table per type, a row per item, a column per agent of each device: has it, another version
(replace it), kept on its device, or an empty spot to copy into. The dialog shows the source, the files or command, asks for the values, and copies.

---

## 20. Terms and compliance

### Antigravity (Section 6 of the Antigravity terms, revised Dec 2026)
- **Allowed:** running the unmodified harness through supported interfaces: a third-party UI (e.g. ACP), as a tool/subagent of another harness, headless CLI, configuration via custom agents, MCP servers, skills, rules, hooks, plugins, prompt extensions.
- **Prohibited:** using Antigravity entitlements/credentials (e.g. OAuth tokens) in software outside the official runtime; modifying or bypassing the runtime; repurposing the harness as a raw model proxy for an external agent loop; sharing/pooling/reselling entitlements.
- **Enforcement:** suspension of Antigravity access (appealable); broader Google account unaffected.

### Anthropic (Claude Code legal & compliance page)
- OAuth/subscription login is for ordinary use of Claude Code and Anthropic's apps; developers may not route requests through subscription credentials or collect/intermediate Claude.ai credentials. An end user signing in to the **unmodified Claude Code binary** with their own subscription is fine.
- Interactive Claude Code uses normal subscription limits; `claude -p` / Agent SDK usage has been billed differently at times in 2026.

### Teams
Antigravity allows `agy` as a tool or subagent of another harness, given complete tasks; Tofu's teams use it that way. Anthropic's terms
forbid "automated or non-human means" of access unless allowed: Claude Code as the orchestrator is ordinary use, while a Claude agent
taking tasks from another agent with no person looking is a gray area, so those handoffs ask the user by default (ADR 0024).

### Rules for Tofu (MUST)
1. Run only the official, unmodified `claude` / `agy` binaries, interactively.
2. Never read, copy, store or proxy agent credentials or tokens.
3. Never inject hidden system prompts or tool definitions, and never drive an agent without explicit user opt-in: Tofu types into an agent only what a person wrote (including queued user messages), what the orchestrator or a lead put in the team's chart (§9.7) wrote, or what an explicit user-started Factory workflow dispatches under quota caps (ADR 0031), always through the agent's own interactive input. Handoffs to Claude agents wait for the user's approval unless the team allows otherwise. Never use an agent as a model proxy. Integration only via hooks (observe-only by default; opt-in Factory guardrails), statusline, transcripts, skills, MCP and `tofu team` (ADR 0024, ADR 0025, ADR 0031).
4. One account per agent per person. No rotation, no sharing.
5. Re-read both policies when upgrading agents or adding integrations.

---

## 21. Configuration (`%APPDATA%\tofu\config.toml`, `~/.config/tofu/config.toml`)

```toml
owner_login = "you@example.com"     # Tailscale login allowed remotely; default: this device's Tailscale login
listen = "127.0.0.1:47800"
cors_origins = []                   # extra browser origins allowed to call the API (S10)

[device]
name = "pc"
tags = ["adobe", "gpu"]

[mux]
backend = "auto"                    # auto | psmux | tmux
binary = ""                         # override path
server_name = "tofu"

[[projects]]
slug = "tofu"
root = 'C:\Users\you\code\tofu'

[sessions]
retention_days = 30                 # ended sessions kept in history; 0 = forever

[budget]                            # in % of the 5-hour window; starting values, Settings win (ADR 0012)
warn_pct = 15
stop_pct = 30
subagent_warn_pct = 5
account_week_stop_pct = 0           # stop all once the account's week is at this; 0 = off (ADR 0048)

[notify]                            # starting values; changes made in Settings win (ADR 0009)
ntfy_url = "https://ntfy.sh"
ntfy_topic = ""                     # setting one turns notifications on
idle_after_minutes = 3

[power]
keep_awake = true
release_after_minutes = 2

[agents.claude]
enabled = true
[agents.agy]
enabled = true
```

---

## 22. CLI

| Command | Purpose |
|---|---|
| `tofu daemon` | run the daemon (foreground) |
| `tofu start` · `tofu stop` | run it in the background (log: `daemon.log` in the data folder) · stop it; agents keep running |
| `tofu install` / `tofu uninstall` | autostart (Scheduled Task at logon / systemd --user / launchd) + `tailscale serve` hint |
| `tofu integrate [--agent claude\|agy] [--remove]` | install/remove hooks + statusline chaining (idempotent, backs up files to `*.tofu.bak`) |
| `tofu doctor` | checks: mux binary + version, Git Bash path, agents + versions, integrations, Tailscale, port, token, config |
| `tofu hook <agent>` | (called by agents) forward hook stdin to daemon |
| `tofu statusline <agent> [--chain CMD]` | (called by agents) forward statusline, print line |
| `tofu new <project> [agent] [--title T]` | new session (+ first agent) |
| `tofu add <session> <agent> [--task T] [--worktree NAME] [--warn %] [--stop %]` | add an agent to a session |
| `tofu team [list]` · `ask <role\|agent> <task>` · `wait <id> [--timeout S]` · `stop <agent>` | (inside an agent of a team) the team, hand out a task, wait for its answer, stop an agent (§9.7) |
| `tofu usage [--json]` | account windows, running and past tasks; inside an agent, its own share and budget (§18) |
| `tofu ls [-a]` | sessions and their agents (`-a`: include history) |
| `tofu attach <agent>` | attach in the current terminal (agent id or 6-char aid) |
| `tofu end <session>` · `tofu rm <session>` | end all agents · delete from history |
| `tofu project add <path> [--slug S]` · `ls` · `rm <slug>` | manage projects |
| `tofu pair` | print a one-time pairing link (S4) |
| `tofu devices [revoke <id>]` | paired devices, or revoke one |
| `tofu token rotate` | new token for this computer (CLI and desktop app) |
| `tofu init [path]` | create `.tofu/` and `.gitattributes` in a repo and register it (§19) |
| `tofu layout <project>` | write `.tofu/layout.json` from the project's live sessions (§19) |
| `tofu restore <repo\|path> [--into DIR] [--start]` | §19 |
| `tofu mcp` | (P2) board MCP server over stdio |

---

## 23. Phases

Order after Phase 3: **5 (reader view), then 4**: the phone needs the reader more than notifications (user, 2026-12-13).

Each phase ends with its acceptance checks passing. Tests: Go unit tests with `mux/fake.go`; integration tests against a real `psmux`/`tmux` server on a throwaway server name (`-L tofu-test`).

| Phase | Scope | Acceptance |
|---|---|---|
| **0. Validate** | Install psmux, Git Bash default shell, Tailscale. Run `claude` and `agy` in psmux. Go through §8.2 checklist. | Both agents usable in psmux; attach/detach from 2 terminals; agents survive closing all terminals; checklist results recorded in `docs/decisions/0001-psmux.md`. |
| **1. Daemon core** | config, store, mux backend (psmux + tmux), session registry, REST sessions, PTY bridge WS, token auth. | `tofu new` + `tofu ls` work; browser page with xterm.js attaches to a session; daemon restart keeps agents and re-discovers them. |
| **2. Web UI v1 + remote** | Svelte app (§13.0 look, tofu-cat logo): multi-daemon client with device picker, projects (add folder; clone/new repo later), sessions with mixed agents, terminal panes, read-only file tree + preview (§16); CORS; `tailscale serve`; pairing link + QR. | From the phone's browser: open a PC session, type, see output; reconnect after backgrounding; browse the project's files; start a session choosing the device. |
| **3. Integrations + state** | First: capture real hook + statusline payloads (and sample transcripts) for both agents into `docs/samples/` (scrubbed) and resolve §9 [VERIFY]s. Then `tofu integrate`, `tofu hook`, `tofu statusline`, state machine, live subagent tracking (§9.5), `/events` WS, attention. | Fixtures committed; states change live for both agents (working → needs_input → idle) in the UI within 1 s; subagents of both appear and finish under their agent. |
| **4. Notifications + power** | ntfy, keep-awake per OS. | Phone notification when an agent needs input; laptop doesn't sleep while an agent works (lid closed, AC). |
| **5. Reader view** | transcript parsers (Claude, then agy, incl. subagent transcripts) from fixtures, phone reader UI, input + key actions, resume ended agents. | Full session usable from phone without opening the terminal for normal prompts. |
| **5.1 Chat on the desktop** | the reader as default view everywhere, live steps, goal and step list, images, details beside the chat. | On the PC, a session opens as a chat; a list of steps advances live with both agents; an image the agent opens is visible. |
| **6. Files** | viewers (md, pdf, image, audio waveform, video, code), watcher, secret masking, editor with ETag. | View a new screenshot, a PDF and an audio waveform from the phone; edit `.env` safely. |
| **7. Desktop app** | Tauri desktop wrap, multi-daemon client, `tailscale status` discovery, native Windows notifications. | Laptop app shows PC + laptop sessions in one list. |
| **8. Worktrees + usage/budgets** ✅ | worktrees, Add agent with task + worktree + budget, usage per task and subagent from transcripts, budgets in % of the 5-hour window, usage view, `tofu usage`. | Reaching its budget interrupts a running agent and blocks new input from Tofu until raised. |
| **9. Board + restore + extension sharing** ✅ | `.tofu/` cards/roadmap UI, start-from-card, `tofu init`, `tofu restore`; sharing skills, MCP servers and plugins between agents and devices (§19.1). | Card created on PC → visible on laptop after git pull → session started from it. A skill picked on the PC works in an agent on the laptop; a shared MCP server asks for its keys there and none are sent. |
| **10. Android app** ✅ | Tauri Android build, pairing via QR, Tofu's own notifications by UnifiedPush, encrypted for the phone (ADR 0014). | APK installed on the phone; works over Tailscale. |
| **P2 backlog** | board MCP server, WoL, Tofu config export/import, POSIX path display, deep links, ACP mode. | — |

---

## 24. Risks

| Risk | Likelihood | Mitigation |
|---|---|---|
| psmux incompatibility with needed commands | Medium | Phase 0 checklist; degrade per feature; `native` backend fallback (§8.5) |
| Agent hook/statusline/transcript format changes | High | Adapters, fixtures, loose parsing, pin versions, terminal fallback |
| Agents stuck on permission prompts while away | High | needs_input notifications (high priority); permission allow-lists in agent settings |
| Host is off when needed | Medium | Decide per task; offline state; optional WoL |
| Laptop sleeps / battery while hosting | Medium | Keep-awake, battery badge, lid setting docs |
| Reboot / Windows Update kills sessions | High | `tofu restore` layout; `claude --resume`; Windows Update active hours |
| Usage limits hit faster in parallel | Medium | Budgets per task and the usage view (§18) |
| Git Bash path conversion / CRLF bugs | Medium | `MSYS_NO_PATHCONV`, `.gitattributes`, native paths in daemon |
| Same project active on two hosts | Medium | Per-project "active on" indicator; branch/worktree per host |
| Terms changes | Low–Med | §20 rules; review on upgrades |
| Maintenance creep | High | Phases; "does Remote Control / Rex / T3 Code already do this?" check before new features |

---

## 25. Open questions

1. **Secrets sync:** sops+age in git, or manual copy?
2. **ntfy:** starts with public ntfy.sh and a secret topic (ADR 0009). Self-host on the VPS later? A server with login would need a token setting.
3. **Frontend:** keep Svelte 5 [DECISION], or React?
4. ~~**Token limits scope**~~: per task, in % of the 5-hour window (ADR 0012).
5. **Board scope:** one board per project (current spec) OK?
6. **Agents updating cards** via the Tofu MCP server (P2): yes/no?
7. **Binary name:** keep `tofu` (OpenTofu collision) or `tofud`?

---

## 26. References

- Claude Code hooks: https://code.claude.com/docs/en/hooks
- Claude Code status line: https://code.claude.com/docs/en/statusline
- Claude Code Remote Control: https://code.claude.com/docs/en/remote-control
- Claude Code setup (Windows/Git Bash): https://code.claude.com/docs/en/setup
- Claude Code legal & compliance: https://code.claude.com/docs/en/legal-and-compliance
- Antigravity hooks: https://antigravity.google/docs/hooks
- Antigravity CLI status line: https://antigravity.google/docs/cli/statusline
- Antigravity CLI headless: https://antigravity.google/docs/cli/headless
- Antigravity CLI usage: https://antigravity.google/docs/cli/commands/usage
- Antigravity terms: https://antigravity.google/terms/
- psmux: https://github.com/psmux/psmux
- tmux control mode: https://github.com/tmux/tmux/wiki/Control-Mode
- Tailscale Serve (identity headers): https://tailscale.com/kb/1312/serve
- Tauri Android distribution / minSdk: https://v2.tauri.app/distribute/google-play/
- go-pty: https://github.com/aymanbagabas/go-pty

---

## 27. Changelog

- **v0.41.0 (unreleased):** Inline diff review comments and per-turn git checkpoints (ADR 0055), Orchestra/OpenCode Windows polish, a built-in
  interactive EN/ES Guide (`#/guide`) with visual UI previews, click paths, and a Chat-vs-Buttons 0-token decision guide, six new cat expressions
  (`celebrate`, `detective`, `coffee`, `shield`, `gamer`, `teacher`), a safe-zone maskable PWA icon, and an interactive marketing website.
- **v0.40.0:** What agents did outlives their context (ADR 0054): the role is told again after any clear, a **Done** panel with each task, its answer
  and its conversation, `--continue`, finished apart from checked, a notice for agents that may be stuck, and a merge queue that checks each branch
  together with main.
- **v0.39.1:** Agents look busy when they are, and ask once (ADR 0053): commands left in the background and work resumed by a hook no longer show
  as resting; the cats, the sidebar and the chat say what each agent does and since when; an approval is told once and answering it twice is no error.
- **v0.39.0:** Codex is managed like the others (ADR 0052): its models, effort and permissions (its own rules, asks first, auto, plan, Turbo), Tofu's
  tools with the right identity, its requests answered as each needs, its account's windows with their real length, and limits in %.
- **v0.38.0:** "Connect OpenCode" really connects it (ADR 0036): Tofu is added to its global config, not to the folder the daemon runs in, and its
  list of servers is read right, so the notice goes away.
  OpenCode is managed like Antigravity (ADR 0051): its model, effort and mode are chosen at the start and live, in teams and schedules too; limits in
  tokens and dollars; its tools show their file or command; and several OpenCode agents in one folder each use Tofu's tools as themselves.
- **v0.37.0:** Factory finishes without anyone there (ADR 0047): agents find `tofu`, Tofu's own MCP tools don't ask in Factory, a task can't
  be marked done before its work is in the checkout and, in a Factory worktree, committed; Claude no longer leaves at the trust dialog, and
  agents that start while panes are being listed are no longer taken for ended.
  Limits per session and for the account's week, a clearer limits panel, and no charge to an agent for what was used elsewhere before it started
  (§18, ADR 0048). Co-Pilot tried with real agents (ADR 0049): Tofu no longer makes an agent's `git commit` fail, Antigravity can write specs, see
  diffs and merge (`spec_write`, `team_diff`, `team_merge`), messages and spec status aren't lost, and an orchestrator keeps waiting while you
  answer a worker. Web: a team's tab stays put when the daemon restarts, a pairing link works in a tab that is already open, the limits panel
  fits the screen, and agent names aren't cut.
  Agents use Tofu's own tools without asking, in every session; those that run the project's scripts only in mode `auto` (ADR 0050).
- **v0.36.0:** Usage reads Antigravity's quota when it is opened and has a Refresh button; a window renewed since its last reading says there is no
  recent data instead of 0 % (§18, ADR 0046).
- **v0.35.1:** The installer updates the daemon also while an agent uses `tofu mcp` (ADR 0015): the file in use is set aside, not overwritten.
- **v0.35.0:** Clearer controls (§13.0): what is used all the time has a name instead of only an icon, the rest is in menus that say what each
  option does; messages between agents fold into one line that says who wrote to whom, with each agent's place in the team (ADR 0045);
  an ACP agent waiting on a connected tool names it instead of "mcp"; the message box has one **+** menu, sessions say their state in words, and the phone's session header is a title and one menu.
- **v0.34.0:** Daemon fixes (ADR 0042): simultaneous ACP permission requests are answered one by one, `CancelHandoff` and budgets really stop ACP
  workers (a budget stop no longer freezes the daemon), files outside `owns` only warn in a shared checkout and are compared with the
  worktree's real base, and a slow cron no longer holds the others.
  Limits (ADR 0043): Factory caps are for the whole account (`account_stop_pct`), Antigravity's quota is also read during turns and open turns
  take their part of a rise, resuming clears shares of old windows, and the panel shows what is left, who used it and when the agent stops (§18).
  Restarts (ADR 0044): ACP agents that ran when the daemon stopped are resumed at its next start, and the port is taken before touching agents.
- **v0.32:** **Chat-First `@mentions`, Factory Turbo Default, Default `tofu mcp`, Lightweight Roles & UI Stability** (v0.29.0, ADR 0036):
  - **UI & Reader Stability Fixes:** Keyed `Conversation` via `ConversationSlot` strictly on `(api, session, agentId, subId)` and `isEnded` so SSE `session.updated` events never reset chat feeds, lose `older()` scroll history, or unmount `<Viewer>` (which no longer mutates `window.history`); isolated `CatLounge` stacking context (`isolation: isolate; z-index: 0`) and standardized global modal/popover z-index layers; fixed `BudgetMeter`/`ContextMeter` popovers with `position: fixed`, dedicated `.fb-btn` styling for Factory Banner buttons, and `@container` responsive icons for `MemoryPanel` (`Memory | Specs | Mailbox`).
  - **Factory Turbo (Full Auto) Default & Registered Project Auto-Trust:** Mapped `mode: "bypass"` to `agy --dangerously-skip-permissions`, `claude --permission-mode 'bypassPermissions'`, and `codex --dangerously-bypass-approvals-and-sandbox` (`codex` `auto` → `-a never`); made Turbo the default in Factory Mode (with visible `Turbo | Auto | Accept edits` selector and 1-click Turbo Relay for live interactive agents); added strict `agent.IsTrustFolderPrompt` auto-confirmation (`settings.auto_trust_projects`, default `true`) strictly scoped to registered Tofu project roots and `.tofu/worktrees/*`.
  - **Default `tofu mcp` + Complete Orchestra Tools:** Added `team_status`, `team_ask`, `team_wait`, and `team_note` to `tofu mcp` (12 compact tools < 600 tokens); registered `tofu mcp` by default in `tofu integrate` (`--no-mcp` opt-out) strictly via each CLI's official `mcp add`/`remove` commands; added `GET /api/v1/mcp/status`, `POST /api/v1/mcp/reconnect`, a Settings **Reconnect MCP** card, and bundled `tofu` skill `v4`.
  - **Prompt Folding, `.tofu/roles/` & Optional Native `--agent`:** Added `splitSystemPrompt` collapsible Hobonichi audit stamps in `Reader.svelte`; slimmed `roleBrief()` ~75%; added `.tofu/roles/<slug>.md` CRUD (`daemon/internal/board/roles.go`, `/api/v1/projects/{p}/roles`) with linked `skills[]` and opt-in project-local native agent sync (`.claude/agents/`, `.agents/agents/`, `.opencode/agents/`) passing `--agent tofu-<role>` so instructions survive `/clear`.
  - **Chat-First `@mentions` & Cat Lounge Direct Editing:** Removed manual `TeamGraph` and `Lounge | Graph` toggle; upgraded `TeamEditor` to an editorial Hobonichi role list; added pencil + right-click **Quick Role Editor** drawer and `+ Add cat` directly in Cat Lounge; added `@` **Agents & Roles** autocomplete + routing/parallel spawning in `Reader.svelte` and Auto-Squad preview/launch in `Home.svelte`.
- **v0.31:** **Configurable Agent Relay & Fallback Chains** (v0.28.0, ADR 0035):
  - **Settings & Per-Role Fallback Rules:** Added `settings.Fallback` (`mode: "off" | "factory" | "both"`, `on_quota`, `on_error`, `max_hops` 1..4, `rules[]` mapping `from_kind` + optional model substring such as `opus` to an ordered chain of `{kind, model, effort, mode}` targets) and optional per-role override `Member.fallback` in teams & blueprints.
  - **Quota-Aware Automatic & 1-Click Manual Relay Engine (`daemon/internal/session/relay.go`):** Automatically triggers in Co-Pilot & Factory (or Factory-only) when an agent hits its 5h quota / Sleep Safe cap (`over_limit`), enters `StateError`, or crashes mid-task while active (ignoring clean idle exits). Inspects real 5h quota pools (`claude`, `agy-gemini`, `agy-3p`) to skip exhausted providers, enforces anti-loop lineage & `MaxHops`, reuses the outgoing agent's exact `cwd`/worktree/branch and role, seamlessly adopts open Orchestra handoffs so `tofu team wait` keeps flowing, posts a concise Mailbox notice, and hands off a zero-extra-LLM Relay Brief (task/handoff, transcript tail, `git status`/`git diff --stat`, and pointers to `tofu mem`/`.tofu/specs/`/`tofu tasks`). Added `POST /api/v1/sessions/{s}/agents/{a}/relay` for 1-click manual relay (works even when auto-relay is `off`).
  - **Settings, TeamEditor & SessionView UI:** Added `FallbackSettings.svelte` in Settings (mode selector, triggers, max hops, rule cards with `<AgentIcon>` + real device `<AgentSpec>` model/effort pickers, 1-click starter presets like `Opus → Carbon → Neon`), per-role fallback overrides + `relay ×N` graph flag in `TeamEditor.svelte`, 1-click `Relay → <backup>` buttons on capped/errored agent banners, and a manual Relay modal in `SessionView.svelte`.
- **v0.30.2:** **Full Stability, Security, PWA Push/Pairing & Hobonichi Unification Sweep** (v0.27.2):
  - **Daemon concurrency, Windows path safety, Tailscale & Web Push:** Guarded `Registry.teamReqs` with `teamReqMu`; blocked Windows NTFS junction escapes in `.tofu/specs/`, `SearchPaths`, and non-git `TakeSnapshot` with unit tests + atomic `SaveSpec` writes; added throttled dynamic Tailscale status refresh (`OwnerFunc`/`URLFunc`); switched VAPID `sub` fallback from `mailto:tofu@localhost` to `https://github.com/krilinxito/tofu` for Apple APNs compatibility; skipped silent `{clear:true}` pushes to browser Web Push endpoints; fixed `QuietNight` so pending alerts deliver once the squad settles; enabled `POST /notify/test` for registered PWA phones without `ntfy`.
  - **PWA Service Worker, Pairing, Notifications & App PIN:** Routed `notificationclick` via `postMessage` so tapping a notification no longer reloads the SPA or relocks the PIN vault; fixed `PairAnother` device fallback & `*.ts.net` URL resolution; made **Phone Push (PWA · encrypted)** the primary Notifications experience in Settings (with subscribed phones list, remove & test, shared reactive `webPush.svelte.ts`, VAPID mismatch re-subscribe, and legacy `ntfy` tucked under an optional `<details>`); serialized PIN vault writes with `#vaultEpoch` and persisted failed-PIN backoff in `localStorage`.
  - **Orchestra, Factory, Board, Diff Gate & Message Queue:** Hardened `--fresh`, `Approve`, `endAgent` (immediate `WaitMany` wakeup), and budget-paused handoff settlement; enforced Factory caps on already-accrued usage & newly added agents and reverted Factory caps on return to Co-Pilot; respected paused teams in failover; exposed the **Blocked** column + Task Graph fields (`role`, `depends_on`, `verify_cmd`, `max_attempts`) in Board/CardDialog/API + server-side max-attempt auto-blocking & capped verification output; tightened Diff Gate prefix boundaries, glob matching (`**`/`*`), git renames, combined `tofu/*` diffs, untracked file scanning, and SQLite persistence for `gate_alerts`; eliminated message-queue retry loops and added session-level queue draining for terminal/background agents.
  - **Design Canvas, Tauri & UI Polish:** Fixed >8 MiB chunked bundle streaming, Tailscale self-port detection, bare `/api/v1/p/{id}` redirects, and inline/static ES module rewriting in `preview.go`; allowed `/api/v1/p/` inside Tauri `stays_inside` and moved `pick_folder`/`local` onto `spawn_blocking`; added mobile **Studio** (`#/studio`) route + Factory toggle in `NewSession`; fixed `Home`, `Automation`, `TerminalPane`, `SessionView`, `TeamBar`, `TeamEditor`, `Reader`, `Projects`, `Files`, `DeviceResources`, `UsageView`, `DesignCanvas`, `MemoryPanel`, `DiffViewer`, `Inbox`, `TeamAlertsFloat`, and `QuickSwitcher` edge cases; completed the Hobonichi/Origami/Hanko/Marengo aesthetic unification across all menus and set dark PWA `theme-color` to `#171718`.
- **v0.30.1:** **Full Mobile PWA + AES-256-GCM App PIN Vault** (v0.27.1, ADR 0034):
  - Added browser/PWA PIN Vault encryption (`web/src/lib/pinVault.ts`, PBKDF2-SHA256 `210,000` iterations + `AES-256-GCM`), wiping plaintext `tofu.devices` on enable, locking on launch and automatically after 2 minutes in the background (`Relock`), adding a touch/keyboard Hobonichi PIN keypad in `Lock.svelte` with progressive failure cooldown, `PinLockSettings.svelte` in Settings (`Set up / Lock now / Change / Remove PIN`), a 1-tap Lock icon in `Sidebar.svelte`, and a gentle mobile PIN setup prompt in `PwaPrompt.svelte`.
  - Transitioned landing (`site/index.html`, `site/app.js`), `README.md`, and `scripts/release.sh` to **Full PWA** on mobile (removing the hero Android APK button; keeping `--with-apk` as an optional release flag).
- **v0.30:** **Anti-Slop & Token Diet** (v0.27.0, ADR 0033):
  - **Engram v2 Memory (`topic_key` upsert + progressive disclosure):** Added `topic_key` & `revisions` columns + unique partial index on `memories`; `tofu mem add --key <slug>` updates decisions in place (bumping `revisions`) instead of duplicating; `tofu mem search`/`list` and MCP `mem_search` return compact progressive indexes by default (`--full` optional); added `tofu mem get <id|key>`, `GET /api/v1/projects/{p}/memories/{id}`, `/internal/mem/{id}`, and MCP `mem_get`.
  - **Mechanical Scope & Anti-Slop Diff Gate + Compact `team diff`:** Added deterministic `git diff` checking (`daemon/internal/board/slop.go`) wired into `tofu tasks done` (`CompleteWithScope`) and `tofu team wait` (`Handoff.GateAlerts` + `TeamBar` badges): hard-blocks edits outside a role's `owns` prefixes (skipping `.tofu/`) and merge-conflict markers (`<<<<<<<`/`>>>>>>>`), and warns on added debug prints, new `TODO`/`FIXME`, or oversized diffs. `tofu team diff` now prints compact `--stat` by default (`--full` or `[path]` for full patches).
  - **Lightweight Spec-Driven Contracts (`.tofu/specs/`):** Added `.tofu/specs/<slug>.md` with strict slug & symlink safety (`daemon/internal/board/specs.go`), REST + `/internal/specs` APIs, `tofu spec list|get|write`, MCP `spec_read`, and a **Specs** tab inside `MemoryPanel`.
  - **Context Rot Guard, Bundled Skill v3 & Opt-In `/anti-slop`:** Added a dismissible Context Rot Guard banner in `SessionView` at `>= 60%` context with 1-click **Save & `/clear`**; updated bundled `tofu` skill to `v3`; added the **Anti-Slop Verifier** built-in role preset; defaulted `fresh: true` on the `design-code` coder worker; and added a 1-click **opt-in** `/anti-slop` starter skill installer in `Extensions` (installed only on explicit confirmation per ADR 0013).
- **v0.29.1:** Visual polish (v0.26.1): neutral marengo & lead-grey (*plomo*) dark mode across app and website while reserving cool moonlit blue strictly for the night Cat Lounge backdrop; replaced left-stripe cards and generic colored dots with origami folded-corner notes + bottom baseline rules, editorial *hanko* stamps, and crisp Claude / Antigravity / OpenCode brand logos.
- **v0.29:** **Tofu Design Canvas**, **Live Co-Pilot ⇄ Factory Mode Switching**, and **Unified Hobonichi Techo Stationery System** (v0.26.0, ADR 0032):
  - **Tofu Design Canvas:** Built-in Figma-style live web preview & visual inspector inside `SessionView` (works in **Solo** and **Squad**, locally and remotely over Tailscale!). Daemon adds a loopback-only preview reverse proxy (`/api/v1/preview/targets`, `/api/v1/preview/sessions`, `/api/v1/p/{id}/{rest...}`) supporting HTTP + WebSocket HMR for any local dev server (`127.0.0.1:<port>`) as well as static project `.html` files (enforcing project root and secret boundaries), injecting a zero-dep visual inspector inside a strictly sandboxed opaque-origin `<iframe>` (no `allow-same-origin` — token-safe). Includes responsive viewports (`Fill`, `1280px`, `768px`, `390px`) with Figma zoom-to-fit, hover/select handles + spacing guides, inline double-click text editing, live Style/Typography/Spacing/Layout tweaking (0 tokens spent), numbered *hanko* annotation pins, automatic dev component `file:line` extraction (Svelte/React/Vue/Astro), and 1-click **"Apply with `<Agent>`"** sending a compact surgical CSS/text diff brief.
  - **Live Co-Pilot ⇄ Factory Switching:** `PATCH /api/v1/sessions/{s}` accepts `factory` alongside `title` (`Registry.SetFactory`), enabling mid-session transitions from interactive Co-Pilot setup into overnight Factory mode (applying Sleep Safe 5h caps to running agents & team members, Quiet Night filtering, Verify Gate, and optional user-editable handoff prompt) and back to Co-Pilot in one click with zero lost context or stopped agents.
  - **Unified Hobonichi Techo / Japanese Stationery Design System:** Subtle 22px Tomoe River paper grid, redesigned cool midnight slate-blue dark theme matching a pixel-aligned minimalist moonlit night studio backdrop (`night.webp`), organic Japanese ink pigments (Aizome indigo, Kitsune ochre, Hanko vermillion, Matcha green), continuous fine graphite hierarchy lines (replacing dashed neon flowchart connectors), and cohesive *Fusen* paper bookmark tabs across the entire app and GitHub Pages site.
- **v0.28.1:** Hierarchical **Tofu Cat Lounge** (v0.25.1): Orchestra sessions render their true multi-level `reports_to` tree inside the Cat Lounge with live animated Bezier communication threads (blue downward task packets, green upward answers, amber approvals) and standby/remote role cats; Home partitions multiple simultaneous sessions into distinct studio zones with top session filter pills; replaced generic glowing-dot status pills with Tofu stationery stamps across the app and GitHub Pages landing/tutorial site (`site/`).
- **v0.28:** Cozy UI overhaul (v0.25.0): Herdr-inspired **Tofu Cat Lounge** (`CatLounge.svelte` with illustrated Day & Night Japanese studio backdrops in `web/public/lounge/` and live animated Tofu cats per agent on Home and inside Squads via `Lounge | Graph`), two-axis Home layout (`Co-Pilot` vs `Factory` segmented control + single unified `Solo / Squad / Blueprint` composer), single-row `TeamBar` with `⋯` overflow menu for board/edit/save/dock, flat hairline lists across `MemoryPanel`, `Inbox`, and `Automation`, and Task Graph dependency/verify badges on `Board`.

- **v0.27:** Complete Tofu vNext roadmap — Fluidity, Real Orchestration, Overnight Factory, and Vanilla PWA Mobile (ADR 0031):
  - **Phase 1 (Fluidity & \$20+\$20 token diet):** Claude `--permission-mode` support (`accept-edits`, `auto`, `plan`, `bypass`), `CreateOpts.Worktree`, trimmed team briefs (delegating CLI reference to the bundled `tofu` skill) and 2,500-char default `tofu team wait` clip, prompt-first Home composer with 1-click Quick Squads (`Design (Claude) + Code (Neon)`), reusable built-in & custom **Role Presets** in `TeamEditor`, **Quick prompt** direct `SKILL.md` creator in `CreateSkillDialog`, per-agent composer **Message Queue** + `Alt+Up` + 1-click Plan button, **Turn Diff** clickable file chips in chat, and desktop **Split View** with 1-click handoff between live agents.
  - **Phase 2 (Shared Memory, Async Mailbox, Task Graph & Local MCP):** Persistent SQLite FTS5 project memory (`tofu mem`, `/projects/{p}/memories`, `/internal/mem`), non-blocking async mailbox (`tofu team msg`/`inbox`, `/sessions/{s}/messages`, `/internal/team/msg`/`inbox`), executable Task Graph over `.tofu/cards` (`tofu tasks ready|add|claim|done|block`, `depends_on`, `role`, `owner`, `verify_cmd`, deterministic Verification Gate with compact 40-line failure tail and attempt counter), zero-dep stdio **`tofu mcp`** server (6 compact tools), bundled `tofu` skill v2, and `MemoryPanel` (Memory + Mailbox + "Save & `/clear`") in `SessionView`.
  - **Phase 3 (Factory Mode):** Explicit `Co-Pilot` ↔ `Factory (Night)` switch persisted on sessions (`sessions.factory`), automatic Sleep Safe per-provider 5h quota caps (`Claude ≤ 65%`, `Neon ≤ 80%`), Quiet Night notification filtering in `notify.Watcher` (suppressing intermediate alerts until completion/cap/error), and Morning Report banner in `SessionView`.
  - **Phase 4 (Vanilla Mobile PWA):** RFC 8292 VAPID P-256 JWT signing in pure Go stdlib (`notify/vapid.go`), `GET /api/v1/push/vapid`, installable PWA (`manifest.json`, `sw.js`, `BrowserPush.svelte` — works on Android Chrome & iOS Safari without `ntfy` or an APK), plus `scripts/install-phone.ps1` for optional signed USB APK installs.

- **v0.26:** Customizable Orchestra layout, floating approvals, soft pause, default `tofu` skill, and duplicate-paste fix (ADR 0030): `TeamBar` supports docking top/left/right or as a draggable/resizable floating window with vertical/horizontal resizers and an independent Graph toggle; pending Claude handoff approvals, remote dispatches, and temporary team requests render in a draggable, viewport-clamped floating card (`TeamAlertsFloat`) always reachable even when the graph is collapsed; added Team Soft Pause (`POST /sessions/{s}/team/pause`, `Team.paused`, `HandPaused`) holding waiters and queuing new delegations while letting running turns finish calmly so the user can guide a worker without interruption; embedded a default English `tofu` skill (`SKILL.md`) installed automatically for `claude` and `agy` via `tofu integrate` and daemon startup (preserving custom user edits and refusing symlinks); fixed duplicate pasted images on Windows WebView2/Chromium by preferring `dt.items` over `dt.files` and deduplicating without `lastModified`.

- **v0.25:** Document & image chat/terminal attachments (`POST /sessions/{s}/agents/{a}/attachments`, up to 25 MB for PDFs, Office docs, text/data/code and images, saved under `.tofu/attachments/` with sanitized names and `.git/info/exclude`), `@` project file mention autocomplete (`GET /projects/{p}/files`, respecting ignore & secret rules), global `Ctrl+K` Quick Switcher across all live/history sessions, projects and actions, 1-click Markdown chat export (`.md`), and 1-click **Fresh session** pre-filling New Session with the same project and agent/team setup.

- **v0.24:** Native **Skills** replace the overlapping Recipes tab (ADR 0029): Automation is simplified to **Crons**; Extensions gains **`+ Create skill`**, which opens a normal interactive chat with Claude Code or Antigravity (optionally wired to a saved Blueprint) to author a native `SKILL.md`; installed skills appear in the chat `/` palette for manual invocation; and live solo coding agents can request a temporary Orchestra from any saved Blueprint via `tofu team start "<blueprint>"` / `tofu team disband` (with confirmation by default in SessionView & Inbox, optional **Always allow** / `settings.teams.auto_start`, `Disband` in TeamBar, and `claude_auto` always off). Started orchestra sessions can also be saved directly as blueprints from `TeamBar` or `Edit team`, and the sidebar cat distinguishes `1 session active` and `Viewing history` from `Nothing running`.

- **v0.23:** Orchestra efficiency & visibility improvements (ADR 0028, §9.7): shared session board (`team_notes` SQLite table, `tofu team note`, `POST/DELETE /sessions/{s}/notes`) for pinning contracts and asset paths across all roles; per-role `owns` folder scope and `fresh` (fresh context per task) toggles; live animated task-flow graph (`TeamGraph` traveling packets downward for active tasks and upward for returning answers, midpoint task pills, pulsing node states), X-ray team spend header, per-node live turn tokens, and clickable file chips in `TeamBar` that open directly in `Files`; optional per-role git worktree isolation (`Member.worktree`, `tofu team ask --worktree <name>`) with commit guidance, worktree diffstat/dirty alerts, and `tofu team diff` / `tofu team merge [--remove]`; first-class non-git support with observe-only disk snapshots before/after handoffs (catching CLI/3D/script-generated outputs), snapshot fallback for `tofu team diff`, folder-ownership brief guidance, and optional 1-click local git init (`POST /projects/{p}/git-init`) with starter `.gitignore` and automatic local exclusion of heavy binaries (> 5 MB); per-role 5h budgets (`Member.warn_pct`, `Member.stop_pct`) in the team editor and blueprints; observe-only file traceability (`Handoff.files`), duration, tokens, pause reasons (`question`/`budget`/`auth`), and live agent context % shown in `tofu team` and `tofu team wait`; SQLite persistence for handoffs (`handoffs` table); explicit context hygiene via `tofu team clear <agent>` (`POST /internal/team/clear`) and `tofu team ask --fresh`; `tofu team cancel <id>` (`POST /internal/team/cancel`); instant event-driven wakeup and multi-ID `tofu team wait <id...> [--any] [--full]` with 8k-char default reply clipping; `tofu team ask --file <path|->`; full role model/effort/mode/brief forwarding in cross-device relay; lighter worker template defaults (`gemini-4-neon-medium`); and sharper, token-efficient editable team briefs.

- **v0.22:** Image paste, drag-drop and attach in chat (`POST /sessions/{s}/agents/{a}/images`, saved under `.tofu/attachments/`, excluded via `.git/info/exclude`) and Ctrl+V image paste in terminals. File browser no longer resets open folders or the selected file when `session.updated` arrives; added folder/file change traceability (`GET /projects/{p}/changes`, `POST /projects/{p}/changes/reset`) using `git status` for git repos and an automatic baseline snapshot with **Reset base** for non-git projects, with `A/M/D/R` badges, parent folder dots and a **Changes** tab. Running shell commands without generating model tokens (`PreToolUse` async hook on Claude, `tool_use` on agy, plus live transcript fallback) now show as **Waiting** like orchestrator mode (`waiting_cmd`), and live turn tokens (`turn_tokens`, `↑ … · ↓ …`) appear next to the walking cat. Fixed 5-hour quota window resets: fresh `0%` readings without `reset_time` and expired reset times now reset account windows, clear live agents' `share_5h` and unlock `over_limit` agents automatically. Desktop sidebar removes the duplicate "tofu" wordmark under the native titlebar and centers the animated cat. Chat messages and markdown code blocks now have direct copy, edit/resend and **Stop & edit** actions, plus a categorized CLI commands palette & `/` slash autocomplete in both chat and terminal views. Upgraded orchestrator node graph with zoom, pan, fit, fullscreen expand, top/bottom ports, animated live handoff edges, double-click to add, per-node `+`/duplicate/delete actions, undo/redo, up to 16 roles (`maxMembers = 16`), and live team editing (`PATCH /sessions/{s}/team`). Extensions now report MCP transport (`stdio`/`http`/`sse`/`ws`/`sdk`) and per-agent incompatibility (`incompatible`, e.g. SSE/WebSocket/OAuth MCPs on `agy`), remove existing `agy` MCP entries before replacing, and display compatibility badges and explanations in the Extensions UI. Added **OpenCode** (`opencode`, auto-discovering OpenCode Desktop's `opencode-cli.exe` on Windows) and **Codex** (`codex`) as terminal-first agents usable in Solo sessions and Orchestra teams, with dedicated CLI command palettes. Added **Crons & Recipes** (ADR 0027, `/crons`, `/recipes`, Automation view; runs user-scheduled flows only while powered on with optional auto-worktree and `stop_pct` cap), **client-mediated project transfer** (`GET /projects/{p}/bundle`, `POST /projects/import`; always excludes secrets and validates `$HOME` paths), **cross-device Orchestra collaboration** (`Member.device`, `HandRemote`, `POST /sessions/{s}/handoffs/{h}/relay`), **Unified Inbox** (`#/inbox`), **Git Diff & Worktree Merge** (`GET /projects/{p}/diff`, `POST /projects/{p}/worktrees/{name}/merge`), and **device CPU/RAM/GPU metrics + Wake-on-LAN** (`GET /device/resources`, `POST /wol`).

- **v0.21:** The desktop app opens the system's folder picker to add a project on this computer (ADR 0026, `pick_folder`). A project
  added before `git init` stayed "not git" for good, so worktrees stayed off; the daemon now checks `.git` again when it lists projects
  (§13.1). An orchestrator blocked in `tofu team wait` shows "Waiting for <role>" (`waiting` on the agent, §9.7) instead of working. A
  budget changed from the meter while the agent ran was never sent (fixed in the client); `GET …/agents/{a}` fills in the budget. `/events`
  sends a ping clients can see, and a device that stops answering shows "Can't reach" with Try again, End when back and Hide here (§11.2,
  §13.3). agy models listed once per effort become one model with an effort picker; `--effort` is never sent next to an id that fixes one
  (§9.3, `GET /models` `base`/`effort`). Clear context types the agent's `/clear` (§9.3, §13.1). Teams get levels (ADR 0025, §9.7): a
  role reports to a lead (`reports_to`), and a lead hands tasks to its own reports only; each role has instructions, a may-use-subagents
  switch and a brief typed before a new agent's first task; `plan_first` has the orchestrator settle the architecture with the user
  first, and the goal is optional. **Blueprints** save a team's architecture (no goal, no project) on the device or in the project's
  `.tofu/blueprints` (`/blueprints`, `/projects/{p}/blueprints`). The org chart is a graph editor, and the Team panel a live graph
  with roles that ask the user flagged and the subagents at work (§13.1).

- **v0.20:** Each agent starts with a model, an effort and, for agy, a permission mode (`--model`, `--effort`, `--mode`; `GET /models/{kind}`),
  kept on the agent and shown on its tab with what it runs on. Sessions are Solo or an **Orchestra** (§9.7, ADR 0024): an org chart of roles,
  `tofu team` for the orchestrator to hand out tasks and wait for their answers, handoffs to Claude agents approved by the user unless the
  team allows otherwise (`POST /sessions/{s}/handoffs/{h}`). §20 rule 3 changes from "never run an agent loop" to "never drive an agent by
  itself". The context meter shows a label and a percentage, also on a phone.

- **v0.19:** Projects can be archived, Scratch included (`PATCH /projects/{p}`, §10.0, ADR 0022). The sidebar shows what runs by project and
  a paged history; projects and their sessions moved to the Projects view, which opens on a project's Sessions (§13.1). Tofu's own dialogs
  replace the browser's confirm and prompt. Subagents open into rows with their context window and tokens, and each agent has a context
  meter (`context` on agents and subagents, §18, ADR 0023).

- **v0.32.2:** Fix New Session Modal Opening Crash (`state_unsafe_mutation`) & Direct Inline Agent/Model Selectors.
  Removed synchronous `$state` write inside `modelsOf()` (fixing Svelte 5 `state_unsafe_mutation` when called from `$derived` in `NewSession.svelte` / `Home.svelte`, covered by `models.svelte.test.ts`), and replaced the nested floating popover in `NewSession.svelte` with direct native Agent and Model `<select>` controls plus an inline Effort/Permissions/Worktree bar (zero modal-over-modal clipping).

- **v0.32.1:** Fixed New Session Agent/Model Popover Clipping & Dynamic CLI Model Detection.
  Moved `NewSession.svelte`'s Agent & Model popover to a viewport-clamped `position: fixed` overlay outside `.body.scroll` with direct clickable model, effort, and permission controls (no clipped native `<select>` or modal scrollbars). Upgraded `daemon/cmd/tofu/models.go` to probe live installed CLIs via `ext.Find` — detecting OpenCode models (`opencode models`), Antigravity models (`agy models`), and Claude Code aliases (`claude --help` + non-secret `settings.json` model) — and enabled `provider/model` IDs for OpenCode ACP sessions in `session/spec.go`, `Home.svelte`, `NewSession.svelte`, and `AgentSpec.svelte`.

- **v0.32.3:** Reliable Turbo (`bypass`) Persistence, Inheritance & Live Orchestra Editing.
  Agents now persist their permission `mode` in SQLite (`agents.mode`), eliminating silent resets back to interactive prompts on restart or resume. `acpSession.OnPermission` checks persisted/team/Factory bypass fallback, prefers `allow_always` (preventing repeated MCP/PowerShell round-trips), and live-switching an ACP agent into `bypass` immediately auto-approves any open permission dialog. `ComposeTeam` (`team_compose`), `NewSession.svelte`, and `Home.svelte` now inherit the chosen permission mode (`bypass`, `auto`, `accept-edits`) across roles and `@mentions`; Claude Code uses `--dangerously-skip-permissions` in `bypass` mode. Live orchestras are now fully editable in place: `PATCH /sessions/{s}/team` (`apply_live`) hot-updates running ACP workers' models, effort, and permissions in ~30 ms, stops workers of removed roles, and optionally relays drifted PTY/provider workers keeping their worktree and context; `POST /sessions/{s}/team/roles/{role}/start` spawns live workers directly from the Quick Role Drawer alongside inline editing of instructions, max workers, stop, and remove.

- **v0.32.0:** Chat-First New Session, Natural-Language Orchestra & Honest Onboarding (ADR 0040).
  Added `integrate.CLIProbe` (`daemon/internal/integrate/cli_status.go`) so `DeviceInfo.Agents` and `Registry` commands advertise only enabled CLIs actually installed on the machine (`exec.LookPath` + `ext.Find` + explicit `config.toml` override; `shell` always available), plus `GET /api/v1/cli/status`, 1-click `POST /api/v1/cli/connect` (hooks + official CLI MCP + bundled skills), version/outdated warnings, and quiet `CliBanner.svelte`. Added `GET /internal/workspace` / MCP `workspace_info` (honest mode, installed CLIs & models, skills, `.tofu/roles/`, anti-hallucination grounding note) and `POST /internal/team/compose` / `Registry.ComposeTeam` / MCP `team_compose` so Solo agents (or orchestrators adding roles) can compose custom teams in natural language with 1-click user confirmation; bumped bundled `tofu` skill to `v7`. Added `POST /api/v1/projects/{p}/attachments` for pre-session attachments, redesigned `NewSession.svelte` and aligned `Home.svelte` into a unified chat-first composer (strictly installed-only `@mentions`, no `Solo vs Orchestra` fork or `Plan first` clutter, discreet collapsed Advanced disclosure), and added in-chat `TeamProposalCard.svelte` in `SessionView.svelte` and `Inbox.svelte`.

- **v0.31.1:** Overlay Stacking, Modal Scrollability & Popover Fixes.
  Introduced a centralized `--z-*` overlay scale in `web/src/app.css` (`--z-float: 40`, `--z-popover: 110`, `--z-sheet: 120`, `--z-subsheet: 140`, `--z-switcher: 160`, `--z-dialog: 200`, `--z-toast: 220`) fixing `ProjectDialog` opening hidden behind `NewSession`, `QuickSwitcher` (`Ctrl+K`) and `Toast` rendering behind open sheets, and primary modal sheets (`AddAgent`, `CardDialog`, `CreateSkillDialog`, `ExtDialog`, `TransferDialog`, `Automation`) sitting below `TeamAlertsFloat` and `PwaPrompt`. Added desktop `max-height` and scrollable bodies to `ProjectDialog`, `AddAgent`, and `SessionView` modals so footer action buttons cannot be clipped off-screen. Fixed `TeamBar`'s floating dropdown and `SessionRow`'s snooze menu clipping via viewport-positioned `position: fixed`, scoped `SessionRow` timestamp hover hiding strictly to triage-enabled rows, and standardized layered `Escape` dismissal across modals and popovers (covered by `web/src/lib/zIndex.test.ts`).

- **v0.31.0:** Inbox-First Triage Flow, Zero-Token Catch-Up, Review Loop Caps, Auto Remote Fleet Dispatch & 180-Day Efficiency Audit (ADR 0039).
  Added SQLite-synced session triage columns (`pinned`, `snoozed_until`, `settled`) exposed via `PATCH /api/v1/sessions/{s}`, with automatic resurfacing on new `needs_input`/turn `attention`/user input and auto-settling on clean worktree merge; defaulted the Sidebar to **Inbox** mode (`Pinned`, `Needs you`, collapsible `Working`, auto-waking `Snoozed`, `Settled & history`) with an instant `Inbox | Projects` toggle and hover quick actions. Added `Ctrl+Enter` send/answer-and-jump in `Reader` & `Question` plus global shortcuts (`Ctrl+Shift+P` pin, `Ctrl+Shift+E` settle & jump, `Alt+]` / `Alt+[` next/prev inbox item). Added deterministic 0-token `GET /api/v1/sessions/{s}/catchup` + quiet `CatchUpBar.svelte` (auto-shown after >5m away with new activity + explicit opt-in "Deep recap" prompt button). Added `Team.max_review_loops` (default 3, configurable 0..10) holding round N+1 in `HandApproval` (`reason: review_cap`) and bumped bundled `tofu` skill to `v6`. Added ADR 0019-safe opt-in `settings.teams.auto_remote_dispatch` with a deduplicated client-side `RemoteRelaySupervisor`. Separated `sessions_retention_days` (default 180d) from `attachments_retention_days` (default 30d) and added 0-token `GET /api/v1/usage/audit`, `tofu audit` CLI, and the `UsageView` Efficiency Audit panel with explicit opt-in Slop Audit and Turn Failures into Checks launchers.

- **v0.30.1:** Native ACP Attachments, Clean Chat Rendering & Attachment Pruning.
  ACP turns (`inputACP`) now inspect the server's `promptCapabilities` and send attached `.tofu/attachments/` files natively — base64 `image` blocks (≤ 4 MiB), base64 `audio` blocks (≤ 6 MiB, with `.mp3/.wav/.ogg/.m4a/.webm` upload support in `files.SaveAttachment` and the web composer), and UTF-8 `resource` embedded-context blocks (≤ 40 KiB) — while keeping heavy binaries and oversized files on disk with a concise size hint and leaving regular `@src/...` repo mentions untouched. ACP user records persist `image_paths` instead of multi-MB base64, and `transcript.Dirs.Image` safely serves user thumbnails from `<cwd>/.tofu/attachments/` (refusing symlinks/junctions and traversal). `Reader.svelte` strips raw `@.tofu/attachments/...` tokens from displayed user and pending bubbles into clean inline attachment links alongside `<Shots>` thumbnails. `Registry.Watch` now automatically prunes orphaned `.tofu/attachments/` files (including worktrees) older than session retention (`30` days default).

- **v0.30.0:** Hybrid ACP Runtime & Multiplexed Swarms (ADR 0037) + Deterministic Checks & 0-Token Wake-Gate Crons (ADR 0038).
  Claude Code stays 100% in interactive `psmux`/`tmux` PTY, while Antigravity (`agy acp --stdio`), OpenCode (`opencode acp`), and Codex (`codex-acp` / `codex app-server`) run over a zero-dependency Go ACP client (`daemon/internal/acp`) with multiplexed 50 ms worker startup, per-session `tofu mcp` injection, `_meta.antigravity.systemPrompt.append`, per-session Turbo vs interactive permissions, live model/effort/mode switching (`PATCH /agents/{a}`), throttled `agy usage --json` refresh, and transparent PTY fallback (`settings.runtime`).
  Projects gain `.tofu/checks/` (`*.sh`, `*.ps1`, `*.py`, `*.js`, `*.mjs`) enforced automatically on `task_done` and `tofu team merge` (with `--skip-checks`), CLI `tofu check`, REST `/projects/{p}/checks`, MCP `project_check`, and `MemoryPanel` Checks tab. Crons add `wake_gate` (0-token script first, wakes AI with pre-digested output only on trigger) and `script` (0-token only) modes plus `bypass`/Turbo permission support. Bundled `tofu` skill bumped to `v5`. Scrubbed live `agy acp` fixtures captured in `docs/samples/acp/`.

- **v0.18:** A session's agents are tabs instead of side-by-side splits; the sidebar lists the last 5 sessions, then every project with its
  sessions and a + to start one there (§13.1). Sessions in which nothing happened are not kept when they end (§10.0, ADR 0021); `POST /sessions` whose first agent fails
  to start now answers with the error and keeps nothing, instead of `201` with a `warning`.

- **v0.33.0:** UX Clarity, Cat-First Navigation, Overlap-Free Cat Lounge, Seamless ACP Queue & 5h/Weekly Limits (ADR 0041): server-side per-`acpSession` follow-up queue eliminating `409 still working` errors; Cat-First navigation dropping redundant `.tabs` when Cat Lounge is open; dynamic `124px`-per-column horizontal-scroll Cat Lounge without resting/mid-edge clutter; SQLite + daemon + UI support for weekly warn/stop limits alongside 5-hour limits (`agents.week_warn_pct`, `agents.week_stop_pct`); unslopped labeled header, `MemoryPanel` (`Notes`/`Specs`/`Checks`/`Messages`), and labeled `Sidebar` footer.
- **v0.17.1:** The Android app tells of new versions and downloads them from the GitHub releases, which now carry the APK (§13.5, ADR 0020).
- **v0.17:** One token per paired device (S2, S4, ADR 0019): pairing links carry a one-time code instead of the token, `POST /pair/codes`,
  `POST /pair/redeem`, `GET/PATCH/DELETE /devices`, `tofu devices`; this computer's own token works only here; revoking a device ends its
  sockets, file links and phone notifications. Every device pairs again.
- **v0.16.1:** Open WebSockets close within seconds once their token stops working (S2); the daemon's page has a CSP (S9); Go 1.27.5 (§7)
  (ADR 0018).
- **v0.16:** The Android app keeps its tokens behind the fingerprint or PIN (S17, ADR 0017): an encrypted vault instead of `localStorage`, a lock at
  start and after 2 minutes away, the pairing code behind another unlock, no backups, `FLAG_SECURE`.
- **v0.15.1:** Remote requests without a Tailscale identity are refused (S3, ADR 0016): tagged devices and Funnel no longer get in with the token
  alone. `/internal` and the API share one check for "came through a proxy" (S7).
- **v0.15:** The desktop app updates itself from the GitHub releases (§13.4, ADR 0015).
- **v0.14.1:** The cat is the user's drawings again, with SVG eyes that blink and look around (§13.0): the
  hand-drawn vector cat's lines did not meet and it had lost its nose.
- **v0.14:** The cat is drawn in vector parts and animated (§13.0); panels can be resized by dragging (§13.1); phone
  notifications have Open and Ignore buttons.
- **v0.13:** Phase 10. The Android app (ADR 0014): one Tauri app for desktop and phone, the Android project kept in `app/src-tauri/gen/android`,
  `scripts/build-apk.sh`; pairing by the QR code (S4); notifications by UnifiedPush through the ntfy app, encrypted for the phone, with
  `GET/POST/DELETE /phones` (§11.1, §14.2) and a `phones` table.

- **v0.12.2:** Stale readings ignored: an idle Claude session repeated an old weekly figure (14 % between readings of 33 % and 35 %), which made the
  next reading look like a 21-point rise (§18).

- **v0.12.1:** The working cat walks and loading shows a running cat, both from the user's six-frame cycles (§13.0). Sessions outside Tofu also
  report their statusline so the daemon updates account windows and excludes their token share when splitting rises; the budget popover shows the
  whole account's 5-hour window alongside the task's share (§18).

- **v0.12:** Phase 9. Board (§17): cards and roadmap endpoints, start a session from a card, Board tab. `tofu init`, `tofu layout`, `tofu restore`
  (§19). Extension sharing (§19.1, ADR 0013): Tofu writes only skill folders and installs MCP servers and plugins with the agents' own commands;
  `GET/PUT /extensions…`, Extensions view. agy's MCP and skills paths verified (§9.3).

- **v0.11:** Phase 8. Budgets in % of the subscription's 5-hour window instead of dollars (§18, ADR 0012): each window's rises split among the agents
  working by their tokens, warn/stop per task, warn-only per subagent. Add agent with task, worktree and budget; worktree endpoints; `GET /usage`,
  `/internal/usage`, `tofu usage`. `usage_samples` replaced by `usage`; `agy usage --json` not polled.
- **v0.10:** Phase 7. Desktop app for Windows with the daemon in its installer (§13.4, ADR 0011), Windows notifications (§14.1), other computers found by the
  daemon instead of the app (`GET /peers`, S16), `tofu start`/`tofu stop`, `POST /stop`. S9 spelled out.
- **v0.9:** Phase 6. Viewers, live tree, editor and secret files (§16, ADR 0010, S6, S15). New endpoints `PUT …/file`, `file/link`, `secrets`; clients say
  what they watch over `/events`. fsnotify became a look each second at what is on screen; Shiki dropped.
- **v0.8:** Phase 4. Notifications through ntfy and keep-awake (§14, §15.3, S14, ADR 0009), `GET/PATCH /settings`, `POST /notify/test`, a `settings`
  table. "Quiet while focused" became "quiet while in use".
- **v0.7:** Phase 5.1. The chat is the default view on the desktop too. Goal and step list of both agents, images of a conversation
  (`transcript/image`, S13), details beside the chat (§9.6, §13.1). agy's finished steps (`done`) were shown as pending: fixed.
- **v0.6:** Phase 5. Reader view (§9.6): parsed conversations of agents and subagents, dialogs read from the screen and answered from the chat, typed
  multi-line messages, resume for both agents (ADR 0008, S12). New endpoints `transcript`, `prompt`, `resume`; `interrupt` dropped (use `keys`).
- **v0.5.1:** Extension sharing planned for Phase 9 (§19.1, S11): the user picks which skills, MCP servers and plugins to share between agents and devices.
- **v0.5:** Phase 3. Real payloads of both agents captured in `docs/samples/` and the §9 [VERIFY]s resolved. Claude hooks are async, which allows
  `PermissionRequest` for an immediate "needs you" (ADR 0007). Background subagents keep an agent `working`. `/events` defined as snapshot +
  whole sessions; `POST /sessions/{s}/seen`. Phase 5 moves before Phase 4.
- **v0.4.2:** Cat expressions mapped to UI states (§13.0). New project / existing folder with a folder picker inside the home folder (ADR 0006, S5 exception). Visual
  direction refined around the user's logo artwork: Nunito, ink outlines, cream/white/warm grey (§13.0).
- **v0.4.1:** Phase 2 scope: device picker + browser multi-daemon client (ADR 0005, S10 CORS), pairing link in URL fragment, read-only file tree pulled forward from Phase 6. `owner_login` defaults to the device's own Tailscale login (S3). The web UI uses hash routes (`#/s/<device>/<session>`) so deep links and the phone's back button work. psmux/tmux status bar off.
- **v0.4:** Model Project → Session → Agent → Subagent (ADR 0004): sessions are chats that can mix agents; projects managed in the UI/CLI with a Scratch project; 30-day history retention; subagent tracking planned (§9.5).
- **v0.3.3:** Visual direction (§13.0): minimal, Rex + Claude app references, cream light / grey dark, tofu-cat logo.
- **v0.3.2:** Phase 1. One multiplexer session per agent session, targeted by name (ADR 0002). WebSocket token via subprotocol (ADR 0003). Go 1.26+.
- **v0.3.1:** Phase 0 psmux checklist verified on psmux 3.4.0 (ADR 0001). Attach must `select-window` explicitly; `pane_dead_status` unreliable. Agent payload fixture capture moved from Phase 0 to the start of Phase 3 (Phase 1–2 don't consume them; capture with the real `tofu hook`/`tofu statusline`).
- **v0.3:** Named **Tofu**. Windows-first (psmux + Git Bash), multi-OS via `mux.Backend`. Formal spec: repo layout, interfaces, adapters with real hook/statusline schemas, state machine, SQLite schema, `.tofu/` format, API, auth, CLI, config, phases with acceptance checks, compliance for both agents.
- **v0.2:** PC not always on → peer model, usage modes, keep-awake.
- **v0.1:** Initial draft.
