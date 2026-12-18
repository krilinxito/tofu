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

Tofu pairs a lightweight Go daemon (`tofu`) with a fast Svelte 5 + Tauri 2 desktop and Android app so you can run **Claude Code**, **Antigravity CLI (`agy`)**, **OpenCode**, **Codex**, and **Git Bash shells** in parallel inside a real terminal multiplexer (**psmux** on Windows, **tmux** on Linux/macOS) — and control them seamlessly from your PC, laptop, or phone over **Tailscale**.

### Core principles
- **A window, not a harness:** Agents always run as their official, unmodified CLIs inside real multiplexer panes. You can attach from any terminal at any time.
- **Zero credential touching:** Tofu never reads, copies, or proxies agent auth files or model APIs. Agent hooks are strictly observe-only.
- **Sessions survive everything:** Closing the app, restarting the daemon, or dropping network never kills a running agent.
- **Private by default:** The daemon binds `127.0.0.1` only, requires per-device bearer tokens, and uses Tailscale identity headers for remote access.

---

## Highlights

### Orchestra Mode & Cross-Device Collaboration
Build multi-agent org charts with a visual node editor (zoom, pan, top/bottom ports, undo/redo, up to 16 roles, live & post-session team editing, and reusable blueprints). Assign specific roles to another paired machine or tag (for example, routing GPU rendering or heavy builds to your desktop PC from your laptop over Tailscale) while keeping user approvals intact.

### Unified Inbox & Approvals
Monitor every paired machine from a single screen: approve, edit, or refuse team handoffs, dispatch remote cross-device tasks, jump straight to agents waiting for input, and clear finished notifications.

<p align="center">
  <img src="docs/screenshots/inbox.png" alt="Tofu Unified Inbox across paired devices" width="100%" />
</p>

### Scheduled Crons & Reusable Recipes
Schedule recurring agentic flows (Solo or Orchestra blueprints) that run **only while the target machine is powered on** — with automatic fresh git worktrees, per-run 5-hour quota stop caps, run history, and reusable **Recipes** you can fire in one click.

<p align="center">
  <img src="docs/screenshots/automation.png" alt="Tofu Automation view with scheduled Crons and Recipes" width="100%" />
</p>

### Built-in Files, Change Tracking, Git Diff & Worktree Merge
Browse project files, inspect live changes (`git status` or automatic baseline snapshots for non-git folders), review colorized unified diffs per worktree, merge `tofu/*` branches back to main cleanly, and transfer projects between paired devices (with secrets like `.env` and keys automatically excluded).

<p align="center">
  <img src="docs/screenshots/diff-viewer.png" alt="Tofu dark mode Git Diff and Worktree merge viewer" width="100%" />
</p>

### Desktop & Mobile (Android / Browser)
Built for phones from day one: touch-friendly chat reader, swipeable tabs, on-screen terminal keys, biometric vault lock on Android, push notifications via ntfy/UnifiedPush, and live CPU / RAM / GPU / VRAM badges with Wake-on-LAN.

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

### More built-in tools
- **Rich Chat & Terminal:** Paste/drag-drop images in both chat and terminal, copy messages and code blocks, stop & edit mid-turn, and trigger CLI slash commands from a categorized `/` palette.
- **Usage & Budgets:** Track 5-hour and weekly subscription windows, live turn tokens beside the walking cat, context meters, and per-task warn/stop budgets.
- **Cross-Agent Extensions:** Sync skills, MCP servers, and plugins across devices and agents with upfront MCP transport/OAuth compatibility checks.
- **Project Board:** Local `.tofu/cards` kanban board and roadmap with one-click session launch per card.

---

## Supported Agents

| Agent | Default View | Features |
|---|---|---|
| **Claude Code** (`claude`) | Chat + Terminal | Structured transcript, dialogs, subagents, context & quota budgets, hooks, skills/MCP/plugins |
| **Antigravity CLI** (`agy`) | Chat + Terminal | Structured transcript, dialogs, model/effort/mode pickers, subagents, budgets, skills/MCP |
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
