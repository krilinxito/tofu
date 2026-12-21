<div align="center">
  <img src="web/public/logo.png" alt="Tofu logo" width="112" />
  <h1>Tofu</h1>
  <p>
    <strong>A personal, CLI-first workspace for running coding agents in parallel across Windows, laptop and phone.</strong>
  </p>
  <p>
    <em>A window onto your agents — never a harness.</em>
  </p>
  <p>
    <a href="https://github.com/krilinxito/tofu/releases/latest">Latest Release</a> ·
    <a href="docs/INSTALL.md">Install Guide</a> ·
    <a href="docs/MANUAL.md">User Manual</a> ·
    <a href="docs/DESIGN.md">Design Spec</a>
  </p>
</div>

---

<p align="center">
  <img src="docs/screenshots/session-orchestra.png" alt="Tofu Orchestra session with live node graph, chat reader, steps and device resource monitor" width="100%" />
</p>

## What is Tofu?

Tofu pairs a lightweight Go daemon (`tofu`) with a fast Svelte 5 + Tauri 2 desktop and Android app so you can run **Claude Code**, **Antigravity CLI (`agy`)**, **OpenCode**, **Codex**, and **Git Bash shells** in parallel inside a real terminal multiplexer (**psmux** on Windows, **tmux** on Linux/macOS) — and steer them seamlessly from your desktop PC, laptop, or phone over **Tailscale**.

Instead of juggling ten terminal windows or giving up your official CLIs for a wrapper that proxies your credentials, Tofu gives you a clean, real-time control room on top of the exact tools you already use.

### Core principles
- **A window, not a harness:** Agents always run as their official, unmodified CLIs inside real multiplexer panes. You can attach from any terminal at any time.
- **Zero credential touching:** Tofu never reads, copies, or proxies agent auth files or model APIs. Agent hooks are strictly observe-only.
- **Sessions survive everything:** Closing the app, restarting the daemon, updating Tofu, or losing Wi-Fi never kills a running agent.
- **Private by default:** The daemon binds `127.0.0.1` only, requires per-device bearer tokens, and enforces Tailscale owner identity on remote access.

---

## How the pieces fit together

Tofu keeps your workflow simple with **four building blocks** that work together cleanly:

| Building block | What it is for | Example |
|---|---|---|
| **Solo session** | Fast 1-on-1 work with one or more agents side by side in tabs. | Fix a bug with Claude Code while keeping a Git Bash shell tab open next to it. |
| **Orchestra & Blueprints** | Multi-agent org charts (up to 16 roles, 4 levels deep) where an orchestrator delegates parallel work to specialized roles. Save any team — before or mid-session — as a reusable **Blueprint** (on your device or inside `.tofu/blueprints/` in git). | Opus leads and reviews; two Gemini Neon workers build frontend & backend in isolated git worktrees; a remote GPU PC runs heavy builds/renders. |
| **Native Skills** | Reusable instructions & workflows saved as real `SKILL.md` files (with natural-language triggers + manual `/skill` commands in chat). Create them interactively with **`+ Create skill`** and optionally wire a skill to spin up a **temporary Blueprint orchestra** on demand. | Say *"prepare the PR"* (or type `/pr-review`): your solo agent asks your OK (or auto-starts), spins up your PR Review blueprint temporarily, delegates checks, and disbands the workers when done. |
| **Crons** | Scheduled Solo or Blueprint runs on a specific project and clock — only while the computer is powered on, never auto-retrying behind your back. | Weekday 09:00 repo health check in a fresh worktree capped at 10% of your 5-hour quota. |

---

## What you can do with Tofu

### 1. Run parallel multi-model teams (Orchestra Mode)
Design an org chart with a visual drag-and-drop node editor (zoom, pan, top/bottom ports, undo/redo, up to 16 roles, and live mid-session editing):
- **Mix the best models per role:** pair Claude Opus for architecture & code review with Gemini Neon, OpenCode, or Codex for fast parallel implementation.
- **Keep parallel workers from colliding:** give roles their own **git worktree** (`tofu/<role>-<id>`), assign **owned folders** (`models/`, `src/ui/`), enable **fresh context per task** (`/clear` between unrelated tasks), and pin shared contracts or asset paths on the **Shared Session Board** (`tofu team note`).
- **Works even without git:** for non-git projects (game assets, 3D scenes, scripts), Tofu tracks disk changes with automatic before/after handoff snapshots and offers **1-click local git init** that auto-ignores secrets and heavy binaries (> 5 MB).
- **Live task-flow visibility:** watch animated task packets flow down to workers and answers return up, see live turn tokens, per-role 5-hour quota budgets, clickable changed-file chips, and **Save blueprint** from any running or past orchestra session.
- **Cross-device delegation:** route any role to another paired machine or tag (for example `gpu` or `studio-pc`) over Tailscale while keeping daemons completely isolated and user approvals intact.

### 2. Turn repeatable workflows into Native Skills (+ Temporary Orchestras)
- **Create skills by chatting:** open **Extensions → `+ Create skill`**, pick Claude Code or Antigravity (and optionally attach a saved Blueprint), and describe your workflow in plain language. Your agent interviews you and writes the official `SKILL.md`.
- **Call skills manually or automatically:** invoke any installed skill from the chat `/` command palette, or let the agent trigger it automatically from its natural-language description.
- **On-demand temporary orchestras:** a skill can run `tofu team start "<blueprint>"` inside a normal solo session to temporarily turn your agent into an orchestrator with that blueprint's roles, and `tofu team disband` when finished — stopping temporary workers and returning cleanly to solo mode. By default Tofu asks for confirmation (**Approve / Always allow / Decline**), with an optional auto-start toggle in **Settings → Teams**.
- **Sync across agents and devices:** copy skills, MCP servers (secret-free, with transport/OAuth compatibility checks), and plugins between Claude Code, Antigravity, and your paired machines in one click.

### 3. Supervise everything from one Unified Inbox (Desktop & Phone)
Monitor all your paired computers from a single screen: approve, edit, or refuse Claude handoffs and temporary team requests, dispatch/sync remote cross-device tasks, jump straight to agents waiting for input, and clear finished alerts — with native Windows notifications and encrypted Android push notifications via ntfy/UnifiedPush.

<p align="center">
  <img src="docs/screenshots/inbox.png" alt="Tofu Unified Inbox across paired devices" width="100%" />
</p>

### 4. Schedule recurring flows with Crons
Run Solo or Blueprint sessions on a schedule (hourly, daily, weekdays, or custom cron) with automatic fresh git worktrees, per-run 5-hour quota caps, and full run history — strictly while the machine is on, with zero silent retries.

<p align="center">
  <img src="docs/screenshots/automation.png" alt="Tofu Automation view with scheduled Crons" width="100%" />
</p>

### 5. Review diffs, merge worktrees, browse files & transfer projects
Inspect live changes (`git status` or non-git snapshots), review colorized unified diffs per worktree, merge `tofu/*` branches cleanly back to main, preview images/PDFs/audio/video/Markdown, edit `.env` secrets with masked values, and transfer whole projects between paired devices over Tailscale (secrets and build caches automatically excluded).

<p align="center">
  <img src="docs/screenshots/diff-viewer.png" alt="Tofu dark mode Git Diff and Worktree merge viewer" width="100%" />
</p>

### 6. Control from Desktop & Android with Hardware & Quota Awareness
Built for phones from day one: touch-friendly chat reader, swipeable tabs, on-screen terminal keys, biometric vault lock on Android, live CPU / RAM / GPU / VRAM badges with Wake-on-LAN, 5-hour & weekly subscription quota meters, per-agent context bars with `/clear`, and hard stop budgets that keep runaway turns in check.

<div align="center">
  <table>
    <tr>
      <td align="center" width="50%">
        <img src="docs/screenshots/mobile-session.png" alt="Tofu mobile session view" width="320" /><br />
        <sub><b>Session & Team bar on mobile</b></sub>
      </td>
      <td align="center" width="50%">
        <img src="docs/screenshots/mobile-projects.png" alt="Tofu mobile Diff viewer" width="320" /><br />
        <sub><b>Project Diff & Transfer on mobile</b></sub>
      </td>
    </tr>
  </table>
</div>

---

## Supported Agents

| Agent | Default View | Features |
|---|---|---|
| **Claude Code** (`claude`) | Chat + Terminal | Structured transcript, interactive dialogs, subagents, context & quota budgets, hooks, skills (`/` & `+ Create skill`), MCP, plugins, temporary & permanent Orchestras |
| **Antigravity CLI** (`agy`) | Chat + Terminal | Structured transcript, interactive dialogs, model/effort/mode pickers, subagents, budgets, skills (`/` & `+ Create skill`), MCP, temporary & permanent Orchestras |
| **OpenCode** (`opencode`) | Terminal | Auto-discovers CLI & OpenCode Desktop binary, worktrees, Orchestra roles, `/` command palette |
| **Codex** (`codex`) | Terminal | Optional `--model`, worktrees, Orchestra roles, `/` command palette |
| **Shell** (`shell`) | Terminal | Git Bash (Windows) / default shell (Linux & macOS), image paste, quick git commands |

---

## Quick Start (Windows)

1. **Install prerequisites:** [Git for Windows](https://git-scm.com/download/win), your preferred agent CLI(s), and **psmux**:
   ```powershell
   winget install marlocarlo.psmux
   ```
2. **Install Tofu:** Download and run `Tofu_<version>_x64-setup.exe` from the [latest release](https://github.com/krilinxito/tofu/releases/latest). Opening the desktop app starts the local daemon automatically.
3. **Connect observe-only agent hooks:**
   ```powershell
   & "$env:LOCALAPPDATA\Programs\Tofu\tofu.exe" integrate
   ```
4. **Control from laptop & phone (optional):** Sign into Tailscale on your devices, run:
   ```powershell
   tailscale serve --bg 47800
   ```
   Then open **Settings → Pair another device** in Tofu and scan the QR code from the Android app (or paste the one-time link on another computer).

See [docs/INSTALL.md](docs/INSTALL.md) and [docs/MANUAL.md](docs/MANUAL.md) for the full guide.

---

## Architecture & Development

```text
daemon/   Go 1.27+ HTTP/WebSocket daemon, psmux/tmux backend, SQLite store, cron scheduler
web/      Svelte 5 + Vite + TypeScript UI (xterm.js, CodeMirror 6, pdf.js, wavesurfer.js)
app/      Tauri 2 wrapper for Windows desktop (auto-updater, tray, sidecar) and Android APK
docs/     Design spec (DESIGN.md), user manual (MANUAL.md), ADRs (decisions/)
```

### Build & test locally

```bash
# Daemon (Go)
cd daemon && go build ./... && go test ./...

# Web UI (Svelte 5)
cd web && pnpm install && pnpm check && pnpm test && pnpm build

# Desktop installer (Windows)
./scripts/build-app.sh

# Android APK
./scripts/build-apk.sh
```

---

## Documentation

- [Installation Guide](docs/INSTALL.md)
- [User Manual](docs/MANUAL.md)
- [Design Specification](docs/DESIGN.md)
- [Architecture Decision Records](docs/decisions/)
