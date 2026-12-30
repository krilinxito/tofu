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
    <a href="https://krilinxito.github.io/tofu/">Website &amp; Tutorial</a> ·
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
- **Zero credential touching:** Tofu never reads, copies, or proxies agent auth files or model APIs. Agent hooks are observe-only by default (opt-in guardrails only for Factory verification).
- **Sessions survive everything:** Closing the app, restarting the daemon, updating Tofu, or losing Wi-Fi never loses a session. Claude keeps working; Antigravity, OpenCode and Codex are resumed after a daemon restart.
- **Private by default:** The daemon binds `127.0.0.1` only, requires per-device bearer tokens, and enforces Tailscale owner identity on remote access.
- **Tuned for \$20 subscriptions & zero slop:** Engram-style upsert memory (`tofu mem --key` + progressive search index), lightweight `.tofu/specs/` contracts, mechanical Scope & Anti-Slop Diff Gates (`owns` + conflict/debug checks), Context Rot Guard (`≥60%` Save & `/clear`), per-provider Sleep Safe 5h quota caps, and local deterministic verification gates keep both token burn and code quality tight.

---

## How the pieces fit together

Tofu keeps your workflow simple with **four building blocks** that work together cleanly:

| Building block | What it is for | Example |
|---|---|---|
| **Tofu Cat Lounge & Quick Start** | Cozy living studio on Home (and inside any Squad via **Lounge \| Graph**) where every live agent appears as a real animated Tofu cat coding, directing, resting, or calling for you — click any cat to jump straight in. Below it, one clean two-axis composer separates **Co-Pilot (Day)** vs **Factory (Night)** from **Solo / Squad / Blueprint**. | Watch Claude and Gemini Neon work side by side in the sunlit studio, or flip to **Factory** to watch the room shift into a moonlit night studio with Sleep Safe caps. |
| **Squads, Role Presets & Anti-Slop Gates** | Multi-agent teams (from 1-click **Design + Code** Quick Squads with `fresh` coders up to 16-role org charts) with built-in presets including **Anti-Slop Verifier**, live **Split View**, async **Mailbox** (`tofu team msg/inbox`), **Engram v2 Memory** (`tofu mem --key` upsert + progressive search), **`.tofu/specs/` contracts** (`tofu spec`), and **Mechanical Diff Gates** enforcing role `owns` & flagging debug/TODO leftovers automatically. | Claude Sonnet designs a contract in `.tofu/specs/` and reviews on the left while Gemini Neon Medium codes fresh per task in parallel on the right — Tofu checks diff scope automatically before `done`. |
| **Tofu Design Canvas (Visual Web Editor)** | Built-in Figma-style live web preview right inside any **Solo** or **Squad** session (locally or over Tailscale). Proxies any local dev server (`localhost:5173`, `:3000`, etc. with HMR) or static project `.html` file with zero project dependencies: tweak typography, spacing, colors, radius, and inline text live (0 tokens spent), drop numbered *hanko* design notes, and send exact CSS diffs + component `file:line` hints straight to your active agent in 1 click. | Open your Vite/Next app next to a solo Claude Code chat, visually refine the hero layout and button fill, and click **Apply with Claude Code**. |
| **Live Co-Pilot ⇄ Factory Switching** | Start interactively in **Co-Pilot** mode (designing architecture, refining UI in Design Canvas, queuing cards) and hand off that exact running session to overnight **Factory** mode right from the header — applying Sleep Safe 5h caps, Verify Gates, Quiet Night, and Provider Failover without losing context — then flip back to **Co-Pilot** in 1 click the next morning. | Pair with Claude + Gemini Neon in the evening, then click **Co-Pilot → Hand off to Factory** before bed without restarting a single agent. |
| **Factory Mode (Overnight)** | Toggle **Factory (Night)** on Solo or Squad sessions: isolated git worktrees, executable **Task Graph** over `.tofu/cards` (`tofu tasks`) with local **Verification Gates** (tests/build), **Quiet Night** (0 spam, 1 morning summary), **Sleep Safe** 5-hour quota caps (`Claude ≤ 65%`, `Neon ≤ 80%`), automatic **Provider Failover** (if one provider hits its 5h cap, active roles on other providers keep advancing independent tasks while the paused role waits cleanly), and a **Morning Report** banner with 1-click **Resume** once the 5h window resets. | Queue 5 cards before bed with `pnpm test` as the verification gate, cap 5h spend, let Neon keep shipping if Claude hits its cap, and wake up to reviewed diffs ready to merge. |
| **Native Skills & Opt-In `/anti-slop`** | Create reusable `/prompts` in 5 seconds via **Quick prompt**, design full `SKILL.md` workflows interactively with **`+ Create skill`**, or install Tofu's opt-in **`/anti-slop`** engineering skill in 1 click from **Extensions** (only on your confirmation — never injected silently). | Save `/review-diff` or install `/anti-slop` directly to Claude & Antigravity, or wire a skill to spin up a temporary Blueprint orchestra and disband when done. |
| **Crons & Local MCP** | Scheduled Solo or Blueprint runs while the PC is on, plus a zero-dep stdio **`tofu mcp`** server exposing 8 compact tools (`mem_search`, `mem_get`, `mem_save`, `spec_read`, `task_ready`, `task_claim`, `task_done`, `team_msg`) natively to any agent. | Weekday 09:00 repo health check in a fresh worktree, or `claude mcp add tofu -- tofu mcp` for frictionless tool calls without Bash quoting. |

<div align="center">
  <table>
    <tr>
      <td align="center" width="50%">
        <img src="docs/screenshots/home-quick.png" alt="Tofu Cat Lounge in Co-Pilot Day mode with live agents and clean composer" width="100%" /><br />
        <sub><b>Co-Pilot (Day Studio) — live agents in the Tofu Cat Lounge</b></sub>
      </td>
      <td align="center" width="50%">
        <img src="docs/screenshots/home-factory.png" alt="Tofu Cat Lounge in Factory Night mode with moonlit lantern and Sleep Safe caps" width="100%" /><br />
        <sub><b>Factory (Night Studio) — verification gate &amp; Sleep Safe 5h caps</b></sub>
      </td>
    </tr>
  </table>
</div>

---

## What you can do with Tofu

### 1. Run parallel multi-model teams (Orchestra Mode)
Design an org chart with a visual drag-and-drop node editor (zoom, pan, top/bottom ports, undo/redo, up to 16 roles, and live mid-session editing):
- **Mix the best models per role:** pair Claude Opus for architecture & code review with Gemini Neon, OpenCode, or Codex for fast parallel implementation.
- **Keep parallel workers from colliding:** give roles their own **git worktree** (`tofu/<role>-<id>`), assign **owned folders** (`models/`, `src/ui/`), enable **fresh context per task** (`/clear` between unrelated tasks), and pin shared contracts or asset paths on the **Shared Session Board** (`tofu team note`).
- **Works even without git:** for non-git projects (game assets, 3D scenes, scripts), Tofu tracks disk changes with automatic before/after handoff snapshots and offers **1-click local git init** that auto-ignores secrets and heavy binaries (> 5 MB).
- **Live task-flow visibility:** watch animated task packets flow down to workers and answers return up, see live turn tokens, per-role 5-hour quota budgets, clickable changed-file chips, and **Save blueprint** from any running or past orchestra session.
- **Cross-device delegation:** route any role to another paired machine or tag (for example `gpu` or `studio-pc`) over Tailscale while keeping daemons completely isolated and user approvals intact.

### 2. Design & tweak live web apps like Figma (Design Canvas — Solo & Squad)
Open **Design Canvas** from any session header to render your running local dev server (Vite, Next.js, Svelte, Vue, Astro, Tailwind — with WebSocket HMR) or static project `.html` files inside a strictly sandboxed preview pane, even remotely over Tailscale:
- **Zero project setup, zero tokens while exploring:** tweak font sizes, weights, colors, fills, border radius, opacity, padding/margin/flex layout, and double-click inline text live on the canvas before asking the agent to touch a line of code.
- **Responsive artboards + component hints:** switch between Fill, Desktop (`1280px`), Tablet (`768px`), and Phone (`390px`) with automatic Figma-style zoom-to-fit, clickable DOM ancestry breadcrumbs, and dev-mode `file:line` extraction (Svelte, React, Vue, Astro).
- **1-click surgical handoff:** drop numbered *hanko* notes on multiple elements and click **Apply with `<Agent>`** to send only the exact CSS/text diff and source hints directly to your active agent.

<p align="center">
  <img src="docs/screenshots/design-canvas.png" alt="Tofu Design Canvas showing live web preview, Figma-style property inspector, numbered hanko pins, and Apply with Claude Code next to a Solo chat" width="100%" />
</p>

### 3. Turn repeatable workflows into Native Skills (+ Temporary Orchestras)
- **Create skills by chatting:** open **Extensions → `+ Create skill`**, pick Claude Code or Antigravity (and optionally attach a saved Blueprint), and describe your workflow in plain language. Your agent interviews you and writes the official `SKILL.md`.
- **Call skills manually or automatically:** invoke any installed skill from the chat `/` command palette, or let the agent trigger it automatically from its natural-language description.
- **On-demand temporary orchestras:** a skill can run `tofu team start "<blueprint>"` inside a normal solo session to temporarily turn your agent into an orchestrator with that blueprint's roles, and `tofu team disband` when finished — stopping temporary workers and returning cleanly to solo mode. By default Tofu asks for confirmation (**Approve / Always allow / Decline**), with an optional auto-start toggle in **Settings → Teams**.
- **Sync across agents and devices:** copy skills, MCP servers (secret-free, with transport/OAuth compatibility checks), and plugins between Claude Code, Antigravity, and your paired machines in one click.

### 4. Supervise everything from one Unified Inbox (Desktop & Phone)
Monitor all your paired computers from a single screen: approve, edit, or refuse Claude handoffs and temporary team requests, dispatch/sync remote cross-device tasks, jump straight to agents waiting for input, and clear finished alerts — with native Windows notifications and encrypted Android push notifications via ntfy/UnifiedPush.

<p align="center">
  <img src="docs/screenshots/inbox.png" alt="Tofu Unified Inbox across paired devices" width="100%" />
</p>

### 5. Schedule recurring flows with Crons
Run Solo or Blueprint sessions on a schedule (hourly, daily, weekdays, or custom cron) with automatic fresh git worktrees, per-run 5-hour quota caps, and full run history — strictly while the machine is on, with zero silent retries.

<p align="center">
  <img src="docs/screenshots/automation.png" alt="Tofu Automation view with scheduled Crons" width="100%" />
</p>

### 6. Review diffs, merge worktrees, browse files & transfer projects
Inspect live changes (`git status` or non-git snapshots), review colorized unified diffs per worktree, merge `tofu/*` branches cleanly back to main, preview images/PDFs/audio/video/Markdown, edit `.env` secrets with masked values, and transfer whole projects between paired devices over Tailscale (secrets and build caches automatically excluded).

<p align="center">
  <img src="docs/screenshots/diff-viewer.png" alt="Tofu dark mode Git Diff and Worktree merge viewer" width="100%" />
</p>

### 7. Control from Desktop & Phone (Full Vanilla PWA + AES-256 PIN Lock — No APK or ntfy)
Built for phones from day one: open your pairing link in **Chrome (Android)** or **Safari (iOS)** and Tofu automatically prompts you to **Install as a full-screen PWA**, enable **native encrypted Web Push (VAPID)** in one tap, and optionally protect your paired device keys with an **AES-256-GCM App PIN** (PBKDF2-SHA256 encrypted vault, zero plaintext tokens on disk, auto-locks after 2 minutes in the background) — no `ntfy`, no APK sideloading, and always up to date with your PC.
Includes touch-friendly chat reader, swipeable tabs, desktop Split View, on-screen terminal keys, live CPU / RAM / GPU / VRAM badges with Wake-on-LAN, 5-hour & weekly subscription quota meters, per-agent context bars with **Save & `/clear`**, and Sleep Safe stop budgets.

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
| **Claude Code** (`claude`) | Chat + Terminal | Structured transcript, interactive dialogs, model/effort/`--permission-mode` pickers, subagents, context & quota budgets, hooks, skills (`/` & `+ Create skill`), MCP (`tofu mcp`), plugins, temporary & permanent Orchestras |
| **Antigravity CLI** (`agy`) | Chat + Terminal | Structured transcript, interactive dialogs, model/effort/mode pickers, subagents, budgets, skills (`/` & `+ Create skill`), MCP, temporary & permanent Orchestras |
| **OpenCode** (`opencode`) | Chat | Model/effort/mode pickers, limits in tokens and dollars, auto-discovers CLI & OpenCode Desktop binary, MCP, worktrees, Orchestra roles, `/` command palette |
| **Codex** (`codex`) | Chat | Model/effort/permission pickers, quota of your ChatGPT plan and limits, MCP, worktrees, Orchestra roles, `/` command palette |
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
   Then open **Settings → Pair another device** in Tofu and scan the QR code with your phone's camera to open Tofu in **Chrome / Safari** — Tofu automatically offers to **Install the PWA** and turn on **encrypted Web Push notifications** (no `ntfy` or APK needed). On another computer, paste the one-time link in Settings.
5. **Optional local MCP (memory, tasks & mailbox without Bash):**
   ```powershell
   claude mcp add tofu -- "$env:LOCALAPPDATA\Programs\Tofu\tofu.exe" mcp
   ```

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
