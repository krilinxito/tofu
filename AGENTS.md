# AGENTS.md: Tofu

Instructions for coding agents (Claude Code, Antigravity CLI) working on this repo.

## What this is
Tofu is a personal workspace for running coding agents in parallel on Windows and controlling them from desktop and phone. **The spec is `docs/DESIGN.md`. Read the sections relevant to your task before writing code.** If code and spec disagree, stop and ask; don't silently pick one.

## Hard rules
1. **Tofu is a window, not a harness** (DESIGN §20). Never write code that:
   - reads, copies, stores or proxies agent credentials/tokens (`~/.claude/.credentials*`, `~/.gemini/**` auth files),
   - calls Anthropic or Google model APIs directly,
   - injects system prompts or tool definitions into agents,
   - drives an agent by itself: Tofu types into an agent only what the user, or a team's orchestrator or a lead the user put
     in the team's chart (`tofu team`, ADR 0024, ADR 0025), wrote. Handoffs to Claude agents wait for the user's approval unless the team allows otherwise; Tofu never retries,
     loops or starts work on its own, and never uses an agent as a model proxy,
   - uses `claude -p`, the Claude Agent SDK, or `agy -p` in core flows.
2. Agent hooks are **observe-only**. For agy, only `SessionStart` (its output is optional). Never register hooks whose output can change agent decisions.
   For Claude Code that means every hook is registered with `"async": true`, which makes Claude ignore its output; the only exceptions are
   `Interrupt` and `SessionEnd`, which have no decision output. `tofu hook` never prints anything (ADR 0007).
3. The multiplexer owns agent processes. Daemon code MUST NOT kill agents on shutdown or restart.
4. Daemon binds `127.0.0.1` only. Every non-internal endpoint requires the bearer token (DESIGN §12).
5. File API paths must stay inside registered project roots. Add a test for every path-handling change.
   The only exception is the folder picker (ADR 0006): folder names only, inside the user's home folder, hidden folders refused.
   The second exception is extension sharing (ADR 0013): Tofu writes only skill folders, `~/.claude/skills/<name>/` and
   `~/.gemini/config/skills/<name>/`, after the user confirms on screen, backing up what it replaces. MCP servers and plugins are
   installed with the agents' own commands; Tofu never edits their config files, and reads MCP servers without their secret values.

## Platform
- Primary: **Windows 10/11**, shell in panes = **Git Bash**, multiplexer = **psmux**. Secondary: Linux/macOS with tmux.
- OS-specific code lives behind interfaces (`mux.Backend`, `power.Inhibitor`, `autostart`) with build tags (`_windows.go`, `_unix.go`). No OS checks scattered through business logic.
- Use native Windows paths in the daemon (`filepath`), never MSYS-style `/c/...` paths. Set `MSYS_NO_PATHCONV=1` when shelling out through bash.
- Line endings: LF in the repo (`.gitattributes`).

## Stack
- `daemon/`: Go 1.27.5+ (latest patch: security fixes), stdlib `net/http`, `coder/websocket`, `aymanbagabas/go-pty`, `modernc.org/sqlite` (no cgo), `BurntSushi/toml`.
- `web/`: Svelte 5 + Vite + TypeScript (no SvelteKit), `@xterm/xterm`, CodeMirror 6, pdf.js, wavesurfer.js, pnpm.
- `app/`: Tauri 2 (desktop + Android), `frontendDist` = `../web/dist`.

## Commands
```bash
# daemon
cd daemon && go build ./... && go test ./...
go test -tags integration ./internal/mux/...   # needs psmux or tmux installed; uses server name tofu-test
# web
cd web && pnpm install && pnpm dev && pnpm build && pnpm test
# app
cd app && pnpm tauri dev
```

## How to work
- Work **one phase at a time** (DESIGN §23). A phase is done when its acceptance checks pass. Don't start features from later phases.
- Before depending on anything marked **[VERIFY]** in the spec, verify it (run the real tool, capture output into `docs/samples/`) and update the spec.
- Parsers for agent payloads (hooks, statusline, transcripts) are tested against fixtures in `docs/samples/`. Parse loosely: ignore unknown fields, tolerate missing ones, never crash on bad input.
- Record non-obvious decisions as ADRs in `docs/decisions/NNNN-title.md` and update DESIGN.md's changelog.
- Keep functions small and packages focused; prefer the standard library.
- Tests: unit tests use `mux/fake.go`; never touch the user's real multiplexer server or their real agent config in tests (use temp dirs and `-L tofu-test`).
- `tofu integrate` must be idempotent, back up files to `*.tofu.bak`, and only add/remove Tofu's own entries.

## Don't
- Don't add dependencies without a reason in the PR/commit message.
- Don't reformat unrelated files.
- Don't commit secrets, tokens, or real user payloads containing emails/paths (scrub fixtures).
