# Tofu user manual

How to get the most out of Tofu day to day. For installing it on a computer, see [INSTALL.md](INSTALL.md). How it is built under the hood is
in [DESIGN.md](DESIGN.md); you don't need that to use it.

---

## 1. What Tofu is, in one minute

Tofu turns your computers into a unified workspace for coding agents — **Claude Code**, **Antigravity CLI (`agy`)**, **OpenCode**, **Codex**,
and **Git Bash shells** — that you can steer from the same desktop, your laptop, or your phone.

- **Real CLIs, never a wrapper:** Agents run unmodified in real terminals inside a multiplexer (**psmux** on Windows, **tmux** on Linux/macOS).
  Tofu never reads your logins, never calls Anthropic or Google APIs, and never injects hidden system prompts.
- **Sessions survive everything:** Closing the app, restarting the daemon, installing a Tofu update, or dropping Wi-Fi never stops an agent running in a
  terminal, like Claude. Antigravity, OpenCode and Codex restart with the daemon: Tofu resumes their conversations by itself, but a turn in progress
  is cut short and you have to tell the agent to go on.
- **Private across devices:** Each host computer runs a tiny local daemon (`tofu.exe`) listening on `127.0.0.1`. Your laptop and phone reach it
  exclusively over **Tailscale** using per-device tokens — nothing is exposed to the public internet.

### Mental model: choosing the right tool in Tofu

| Feature | When to use it | Example |
|---|---|---|
| **Solo session** | Direct, linear work where you talk to 1–2 agents yourself. | Debug an endpoint with Claude Code while running tests in a Shell tab. |
| **Orchestra** | Parallel or multi-model work: one **orchestrator** splits a goal and delegates to specialized roles. | Opus plans and reviews; two Gemini Neon workers implement frontend and backend in parallel worktrees. |
| **Blueprint** | A saved Orchestra org chart (roles, hierarchy, instructions, budgets — no goal or project) to reuse anytime, locally or via `.tofu/blueprints/` in git. | *"Full-stack team"* or *"Game asset pipeline"* saved once and launched on any project — or saved straight from an active session. |
| **Skill** | A reusable workflow/prompt stored as a native `SKILL.md` (with a natural-language trigger + manual `/skill` command). Can optionally activate a **temporary Blueprint orchestra** on demand. | *"When I ask to prepare a PR, spin up my PR Review blueprint, check diff & tests, write the PR summary, then disband the team."* |
| **Cron** | A scheduled Solo or Blueprint run on a specific project and clock (only while that PC is on). | Weekday 09:00 dependency & test audit in a fresh worktree capped at 10% of your 5-hour quota. |
| **Inbox** | One screen for everything across all your devices that needs your attention. | Approve a Claude handoff or temporary team start, dispatch a remote GPU role, or answer a question from your phone. |

### Key terms

| Word | What it is |
|---|---|
| **Device / Computer** | A machine running the Tofu daemon (your desktop PC, laptop, GPU workstation). Shows live CPU, RAM, and GPU/VRAM usage. |
| **Project** | A folder on a device — git repo or plain non-git folder. |
| **Session** | One piece of work, shown like a chat (or terminal) with one or more agent tabs. |
| **Agent** | One running `claude`, `agy`, `opencode`, `codex`, or `shell` process in its own multiplexer pane. |
| **Subagent** | A helper spawned inside an agent's own process. Tofu displays its status, tokens, context meter, and readable transcript. |
| **Paired device** | A phone, browser, or other computer authorized with its own revocable token. |

---

## 2. First steps

1. Install Tofu on each computer that will run agents ([INSTALL.md](INSTALL.md)), run `tofu integrate` (so Claude and agy report live state,
   usage, and transcripts), and run `tailscale serve --bg 47800` if you want remote access.
2. Open the Tofu desktop app. It starts the local daemon automatically — no pairing needed on the same machine.
3. Pair your phone or second computer (section 3).
4. Start a **Solo** or **Orchestra** session (section 4), or create your first **Skill** in **Extensions** (section 10).

---

## 3. Pairing devices

Pairing issues a dedicated token for one client device. Pair each device with every host computer you want it to control.

### Pair a phone or another computer

1. On the host computer, open **Settings → Pair another device** and press **Show pairing code** (or run `tofu pair` in a terminal).
2. A one-time QR code and link appear with a 5-minute countdown:
   - **Android app:** Settings (or first screen) → **Scan the code**.
   - **Another computer:** **Copy link** and paste it into **Settings → Devices → Paste a pairing link → Add**.
   - **Browser:** open the link directly.
3. Both devices must be signed in to the **same Tailscale account**. To control both computers from each other, pair in both directions.

### Manage and revoke paired devices

Under **Pair another device**, Tofu lists every device paired with that computer, including last-used time:
- **Pencil:** rename the device.
- **✕ (Revoke):** immediately invalidates that device's token, closes its open sockets/terminals and file links, and stops push notifications
  to it. Other paired devices are unaffected.
- **CLI:** `tofu devices` and `tofu devices revoke <id>`.
- **Local master key:** `tofu token rotate` replaces the computer's own local token if needed; the local app picks up the new one automatically.

---

## 4. Sessions, Solo mode, and Chat/Terminal power tools

### Starting a session

Press **New session** (`+` in the sidebar, or `+` next to any project):
1. **Runs on:** pick any online paired computer (with live CPU/RAM/GPU metrics right in the picker).
2. **Project:** pick an existing project or click **New project…** to create/register a folder (uses Windows' native folder picker on desktop).
   **Scratch** is always available for quick chats.
3. **How it works:** **Solo** (faster for small linear tasks) or **Orchestra** (parallel or multi-model teamwork).
4. **Solo options:** choose one or more agents (`claude`, `agy`, `opencode`, `codex`, `shell`), pick each agent's **Model**, **Effort**, and
   **Permissions** mode (`asks first`, `accept-edits`, `auto`, `plan`; OpenCode has its own rules, `plan` and `turbo`; Codex its own rules, `asks first`, `auto`, `plan` and `turbo`), and optionally write a first message and title.

### Chat view vs. Terminal view

- **Claude Code**, **Antigravity (`agy`)** and **OpenCode** open in the structured **Chat reader** by default, built directly from their conversation logs:
  - Tool calls (reads, edits, shell commands) fold cleanly into expandable rows with syntax-highlighted diffs and outputs.
  - **Goal & Steps** stay pinned in a dedicated side panel when the agent maintains a plan.
  - **Documents & Images:** paste (`Ctrl+V`), drag-and-drop, or use **+ → Attach files** in the message box to attach PDFs, Office docs (`.docx`, `.xlsx`,
    `.pptx`), Markdown, text, CSV, JSON, code files, or PNG/JPEG/GIF/WebP images up to 25 MB (saved under `.tofu/attachments/` and
    automatically excluded from git).
  - **`@` project file autocomplete:** type `@` in the chat composer to search and insert relative paths to files in the current project
    (respecting ignore rules and hiding secret files).
  - **Copy, Edit, Stop+Edit & Rewind:** copy any message or code block in one click; while an agent is working, click the pencil button to **stop and
    edit** your last message cleanly. In git projects, Tofu automatically saves a hidden checkpoint (`refs/tofu/checkpoints/…`) before each turn so you
    can click the rewind icon on any earlier message to preview file changes and restore your working tree (saving an undo backup first, with optional
    message prefill and `/clear`). Use **… → Checkpoints** to inspect all turns, restore a backup, or save a manual checkpoint.
  - **Export chat & Fresh session:** use **… → Export chat** in the session header to export the full conversation to clean Markdown (`.md`),
    or click the refresh icon (**Start fresh session with same setup**) to open **New session** pre-filled with the same project and agent or
    Orchestra team.
  - **Quick Switcher (`Ctrl+K`):** press `Ctrl+K` (or click the search icon in the sidebar) to jump immediately to any live or history session,
    project, view, or action across all paired devices.
  - **`/` Command palette & installed Skills:** type `/` or use **+ → Use a command** in the message box to see every CLI command for that agent
    (`/compact`, `/model`, `/plan`, `/clear`, `Shift+Tab`, etc.) **plus all installed Skills** for that agent. Picking a skill fills `/<name> `
    into the composer so you can add context and send it manually.
  - **Interactive questions:** when an agent asks for permission, a plan approval, or multiple-choice input, the options appear as native
    buttons directly in the composer (also on your phone).
  - **What it is doing:** **Running: …** while a command runs (like `pytest` or a build), **Waiting for …** while its team works, and
    **In background: …** when it ended its turn but left something running: Claude goes on by itself when that is done. Live **turn tokens**
    (`↑ … · ↓ …`) show while it works. In the Studio, each cat says the same and for how long.
- **Antigravity**, **OpenCode** and **Codex** have the same chat. Set them to *Terminal* in **Settings** to run them in one instead.
- **Shell** opens directly in the full **Terminal view** (`xterm.js`), also equipped with image paste and a `/` CLI command menu.
  You can switch between Chat and Terminal at any time for Claude.
- **Codex on Windows:** unless Codex's own sandbox is set up, it asks before every change. In *Auto*, Codex's
  own reviewer answers instead of you.

### Multiple agents & git worktrees in one session

Click `+` at the end of the tab bar (**Add agent**) to add another agent or shell to the same session:
- Switch tabs with clicks, **Alt+1…9**, arrow keys, or **Ctrl+Tab** (desktop app). Tabs needing your input highlight in amber with **Needs you**.
- Each coding agent can optionally start in its own **git worktree** (`.tofu/worktrees/<name>`, branch `tofu/<name>`) and with its own 5-hour
  quota budget.

### Subagents & Context hygiene

- When an agent starts subagents of its own, a **Subagents** bar appears above the chat with live status, tokens, context %, and a clickable
  **Read its conversation** view.
- Each agent's header (and Team graph node) displays its **Context meter** (`Context 29% 58k/200k` — amber past 60%, red past 85%). Click it
  between turns and press **Clear context** to confirm and send the agent's native `/clear`. In a team, Tofu tells it its role again with the next message.

### What was done (**Done**)

**Done**, at the top of a session, lists what each agent (or the whole team) has done, also before its context was cleared and in ended sessions:
- Each task shows what was asked, what was answered, the files, how long it took and its tokens. **Read conversation** opens the one it was done in.
- **Done** means the agent ended its turn. **Checks passed / failed / not checked** says whether the project's checks (`.tofu/checks/`) ran on it.
  **Run checks** runs them now.
- Below are the agent's earlier conversations, to read. Work from before this version has no answer stored.

An agent that works for 10 minutes without any sign of progress (30 with a command running) shows **May be stuck**, and you are notified once.
Tofu never stops it by itself.

### End, resume, and history

- **End session** stops all its agents; **×** on a tab stops one agent. Sessions where nothing happened (no messages/tokens) are automatically
  discarded so your history stays clean.
- Ended sessions remain readable in **History** (30 days by default) and can be continued anytime with **Resume**.
- **Sidebar cat moods:**
  - **Walking (`1 agent working`)**: actively generating tokens.
  - **Surprised (`… needs you`)**: waiting on a question, permission, or approval.
  - **Grumpy**: error, sign-in needed, budget cap hit, or device unreachable.
  - **Happy (`… finished`)**: an agent finished a turn you haven't viewed yet.
  - **Loaf (`1 session active` / `Viewing history`)**: live session(s) open and idle/waiting, or you're viewing a past session from History.
  - **Sleepy (`Nothing running`)**: no live sessions and no session open on screen.

---

## 5. Orchestra Mode & Blueprints (Multi-Agent Teams)

Orchestra mode lets you design an org chart of up to **16 roles** (1 orchestrator + up to 15 roles, up to 4 levels deep, up to 6 concurrent
agents per role) where leads split work and delegate to their direct reports using `tofu team` commands.

### Designing & editing a team

Start from a built-in template (**Claude leads, Neon builds**, **Architect, designer and workers**, **Neon leads, Opus reviews**) or any saved
**Blueprint**, then customize it in the visual graph editor:
- **Canvas controls:** drag cards to position, drag top/bottom dots to link a role under any lead, double-click empty canvas to add a role,
  `Ctrl+wheel` to zoom, drag background to pan, **Tidy** to auto-layout as a tree, **Undo / Redo** (`Ctrl+Z` / `Ctrl+Shift+Z`), and fullscreen
  expand.
- **Per-role capabilities:**
  - **Agent, Model, Effort, Permissions mode**, and concurrency (**At once**, 1–6).
  - **Instructions** (`context`, up to 6000 chars) and **May use subagents** switch.
  - **Owns / folders** (e.g. `src/ui/`, `models/, assets/`): tells the lead and worker which paths belong to this role so parallel workers never
    overwrite each other.
  - **Fresh context per task** (`fresh`): automatically runs `/clear` on an idle worker before each task its lead hands it, and tells it its role
    again. For a correction, the lead can ask it to go on where it was (`tofu team ask --continue`).
  - **Own git worktree** (`worktree`): isolates each new worker of that role on its own git worktree & branch (`tofu/<role>-<id>`) with commit
    guidance so leads can review with `tofu team diff` and integrate with `tofu team merge --remove`.
  - **Per-role 5h budget (`Warn at %` / `Stop at %`)**: cap expensive roles individually.
  - **Runs on device / tag** (`device`): delegate this role to another paired machine (e.g. `studio-pc` or `#gpu`) over Tailscale!
- **Plan first:** tells the orchestrator to ask you clarifying questions one at a time, write the architecture plan, and wait for your OK before
  handing out any tasks. The goal itself is optional — leave it blank and the orchestrator asks you what to build.
- **Claude approval safety:** with **Ask me first** (default), every handoff to a Claude role waits for your approval (**Send**, **Edit**, or
  **Don't send**) in the Team panel and Inbox, with desktop/phone notifications.

### Live Orchestra control room (`TeamBar`)

While an orchestra runs (and in ended sessions), the **Team** panel gives you full live observability:
- **Animated task-flow graph:** pulsing nodes (`working`, `waiting`, `needs_input`, `done`) with live animated packets flowing downward while a
  worker runs and upward when answers return, midpoint task pills, and live turn tokens on every card.
- **Who wrote to whom:** in a chat, a task or answer between agents is one line, `Orchestrator → Frontend · Fix the mobile menu · done`.
  Open it to read the whole text or go to the other agent's chat. Bubbles are only what you wrote. Under the agent's name you see who it
  reports to and whom it leads.
- **Team spend X-ray:** shows combined 5-hour quota % and total tokens across all agents of the team right in the header.
- **Shared session board (`Board`):** pin short contracts, API shapes, asset paths, or rules (`tofu team note "..."`) so every role sees them
  when running `tofu team`.
- **Clickable file chips:** each completed handoff lists the exact files edited/written in that turn — click any chip to open it in **Files**.
- **Live team editing (`Edit team`):** add, rename, duplicate, re-link, or tune roles while a session is already running (or on an ended session
  before resuming).
- **Merge queue:** branches go into main one at a time. Each is first joined with main in its own worktree and checked there; main only changes if that
  passes. In **Changes**, **Merge anyway** skips failed checks.
- **Handoffs survive restarts:** all team handoffs and shared board notes persist in SQLite.

### Blueprints (reusable team architectures)

A **Blueprint** stores only the team's architecture (roles, hierarchy, models, instructions, worktree/fresh/owns/budget flags, graph positions,
and `plan_first`) — no goal, no project, and no Claude auto-approval flag.
- **Save from New Session or from any started session:** click **Save blueprint** directly in the `TeamBar` header of any running or ended
  orchestra session (or open **Edit team** to update an existing blueprint or export it to the project).
- **Device vs. Project blueprints:** device blueprints live in Tofu's database; clicking the folder icon writes `.tofu/blueprints/<name>.json`
  inside your project so the blueprint travels with git to every machine.

### Non-git folders in Orchestra mode

Orchestra works smoothly even in folders that don't use git (game projects, 3D renders, scripts, docs):
- Tofu captures observe-only disk snapshots before and after each handoff so `tofu team diff` and changed-file chips still report every created
  or modified file.
- If you want worktrees, unified diffs, and rollback later (without needing GitHub), click **Initialize local git** right inside the editor:
  Tofu creates a local repo with a smart `.gitignore` that versions code/scripts/configs while automatically keeping `.env` secrets, caches,
  and heavy binaries (> 5 MB) local-only.

---

## 6. Native Skills & On-Demand Temporary Orchestras (ADR 0029)

Instead of maintaining separate prompt templates, Tofu builds directly on **native agent Skills** (`SKILL.md`) in **Extensions** (the puzzle
icon) and combines them with your **Blueprints**:

### Create a skill interactively (`+ Create skill`)

1. Open **Extensions** and click **`+ Create skill`**.
2. Pick the **device** and **agent/model** you want to build it with (**Claude Code** or **Antigravity**).
3. Optionally attach a saved **Blueprint (Temporary Orchestra)** — or choose **None — Solo skill**.
4. Optionally jot down a quick idea, then click **Start skill chat**.
5. Tofu opens a normal interactive session where the agent interviews you about the skill's steps and natural-language trigger (`description`),
   shows you the `SKILL.md` for approval, and writes it into `~/.claude/skills/<slug>/SKILL.md` or `~/.gemini/config/skills/<slug>/SKILL.md`.
6. Once saved, it immediately appears in **Extensions** (where you can copy it to your other agent or paired devices) and in the chat `/`
   command palette for manual invocation.

### Temporary Blueprint Orchestras (`tofu team start` / `tofu team disband`)

When a skill has a Blueprint attached, your solo agent can activate that orchestra only for the duration of the skill's task:
1. The agent triggers the skill (automatically from conversation context, or when you run `/<skill>` manually) and calls:
   ```bash
   tofu team start "<blueprint-name>" --reason "Review PR diff and run tests"
   ```
2. **Confirmation by default:** Tofu pauses and displays an approval card right in the session and in your **Inbox** showing the blueprint name,
   reason, and roles, with three choices:
   - **Approve:** activates the temporary team for this session now.
   - **Always allow:** activates it now and turns on **Auto-start temporary teams from skills** (`Settings → Teams`) for future requests.
   - **Decline:** refuses the activation so your agent gracefully continues solo.
3. Once active, your agent becomes the temporary `orchestrator`, the live **Team** panel appears with a `Temporary` badge, and it delegates work
   via `tofu team ask` / `tofu team wait` (Claude worker roles still ask for your approval by default, and 5-hour budgets still apply).
4. When finished, the agent runs `tofu team disband` (or you click **Disband** in `TeamBar`), which stops the temporary worker agents and
   returns your session cleanly to **Solo** mode while keeping your main conversation intact.

---

## 7. Unified Inbox

Open **Inbox** (tray icon in the sidebar footer, with a live unread badge) to triage everything waiting on you across **all** paired computers
at once, sorted by urgency:
1. **Approvals:** Claude handoffs (approve, edit, or refuse) and pending **Temporary team** activation requests (**Approve / Always allow /
   Decline**).
2. **Remote handoffs:** cross-device Orchestra tasks ready to **Dispatch** to the target machine over Tailscale or **Sync reply** back to the
   origin orchestrator.
3. **Needs you:** agents blocked on a permission prompt, question, sign-in, or budget cap.
4. **Finished:** completed turns you haven't looked at yet.

---

## 8. Schedules

Open **Schedules** (in the sidebar footer) to schedule recurring agent runs per device:
- Choose a **Project**, **Schedule** (Hourly, Daily, Daily 03:00, Weekdays 09:00, Weekly, or any 5-field cron expression), **Mode** (Solo agent
  or saved Blueprint), **Prompt**, optional **fresh worktree**, and optional **Stop budget (%)**.
- **Only while powered on:** Crons run only while the host computer and daemon are awake. Missed runs while off/asleep are skipped — no catch-up
  bursts and zero automatic retries.
- Trigger any cron immediately with **Run now**, pause/resume it with the toggle, or expand **History** to open past sessions.

---

## 9. Files, Changes, Git Diff & Cross-Device Transfer

Open **Files** (inside any project or session):
- **File preview & editing:** syntax-highlighted code editor with conflict detection (**Keep mine / Use theirs**), Markdown rendered or raw,
  images, PDFs, audio waveforms, and video — auto-refreshing as agents edit files.
- **Secret files (`.env*`, `*.pem`, `*.key`):** open with every value masked. Reveal one value for 30 seconds, copy, edit, add, or remove keys
  individually; raw secrets never leave the device in bulk.
- **Changes tab:** shows every added, modified, deleted, or renamed file (`A/M/D/R` badges + folder dots), backed by `git status` for git repos
  and an automatic baseline snapshot (with **Reset base**) for non-git folders.
- **Diff, Inline Review & Worktree Merge:** open **Diff** right inside any session (or in **Projects**) to inspect colorized unified diffs with line
  numbers for the main checkout or any `tofu/*` worktree. Click any line number (`+`) — or `Shift+click` for a multi-line range — to leave inline
  review comments across files and send them straight back to an agent in one click, or merge committed worktree branches cleanly back to main.
- **Project Transfer:** send an entire project from one paired computer to another directly through your client over Tailscale (preserving git
  history when present, always excluding `.env*`, keys, certificates, `node_modules`, and build caches, and strictly enforcing `$HOME` path
  safety).

---

## 10. Extensions: Skills, MCP Servers & Plugins

**Extensions** (the puzzle icon) compares user-level **Skills**, **MCP servers**, and **Claude plugins** across all your agents and paired
computers:
- Click **`+ Create skill`** to build a new skill interactively with Claude Code or Antigravity (section 6).
- Click any `+` cell to copy an item where it's missing (Tofu previews every file/command and backs up anything replaced).
- **MCP compatibility & safety:** MCP servers copy **without secret values** (you enter env vars/headers on the target) and show clear
  compatibility badges when a transport or OAuth mode isn't supported by another agent.
- Mark machine-specific items as **Keep on this device only** so they aren't offered elsewhere.

---

## 11. Board and Roadmap

Each project has a **Board** (todo, doing, review, done) and a **Roadmap** stored as plain Markdown files in `.tofu/` so they travel with git:
- Drag cards between columns on desktop, or click **Start session** on a card to launch an agent with that card's details as its task
  (optionally in its own worktree and with a budget) and automatically move it to `doing`.

---

## 12. Multi-Device, Hardware Metrics & Wake-on-LAN

- Every paired computer's sessions appear side by side, labeled by host.
- Live **CPU, RAM, and GPU/VRAM** pills appear in the sidebar and New Session device picker so you can see where you have headroom.
- When a paired desktop PC is offline and another online device on the same LAN is paired, Tofu offers a **Wake (WoL)** button to send a
  Wake-on-LAN magic packet.
- If a host computer goes unreachable mid-session, Tofu flags **Can't reach \<computer\>** with **Try again**, **End when back**, and
  **Hide here**.

---

## 13. Usage and Budgets

**Usage** (gauge icon) tracks what actually matters on subscription plans: your **5-hour** and **weekly** windows across Claude, Antigravity
and Codex (including external sessions outside Tofu so outside work never distorts Tofu's per-agent attribution).
- **Fresh numbers:** opening Usage reads Antigravity and Codex again, and so does **Refresh** (at most once a minute); it sends no message. Claude says its
  numbers only when it answers in a terminal, in Tofu or outside it. *No recent data* means the window was renewed since the last reading.
- Every agent has a **limits button** in its header with what is left of your account (`28% left`). Open it to see who used it (this agent, Tofu's
  other agents, or something outside Tofu) and to set when this agent stops. Shares (`≈`) are estimates.
- **By the agent's own share** (default: warn at **15%**, stop at **30%** of the 5-hour window; subagents warn at **5%**). Set `0` to disable.
- **By the whole session:** all its agents together, on each subscription. Use this for teams: five agents at 30% each never reach their own limit.
- **By the whole account:** agents stop once the account reaches that percentage of its **5 hours** or its **week**, whoever used it. Factory's caps
  work this way. **Settings → Default agent limits** sets a weekly stop for every session; it is off until you set it.
- The panel says which limit comes **next**, and a stopped agent says which one it reached, with a button to raise it. Empty = off. A new session
  takes its limits under **Advanced**.
- **Codex** has the windows of your ChatGPT plan: the free one has a single window of a day, and Tofu shows that instead of 5 hours.
- **OpenCode**, and Codex with an API key, don't say how much of a plan is left. Their limits are in **tokens** (`200k`, `1.5M`) and, for OpenCode, in **dollars** as it
  reports them. They say what they used when a turn ends, so a limit stops them then, not in the middle.
- **Stop budget:** when reached, Tofu sends Escape once and holds new messages until you raise the cap (you can still type directly in the
  terminal anytime — it's a guardrail, not a lock).

---

## 14. Notifications, Power, Desktop & Phone Apps

- **Desktop app (Windows):** native Windows notifications (**Settings → This app**), tray icon (closing the window keeps Tofu in the tray;
  **Quit** never stops agents), **Open when you sign in**, and signed automatic updates (**Update and restart**).
- **Phone (Vanilla PWA — recommended):** open your pairing link in **Chrome (Android)** or **Safari (iOS 16.4+)** over Tailscale. Tofu
  automatically shows an **Install** banner to add it to your Home Screen and a 1-tap **Enable push notifications** banner powered by standard
  encrypted VAPID Web Push (**Settings → This browser (PWA Push)**) — no `ntfy` app and no manual APK install needed.
  - *Xiaomi / Android tip:* turn off **Private DNS** in Android network settings so Tailscale `*.ts.net` names resolve.
- **Optional Android native app (APK):** protected by your phone's fingerprint or PIN (auto-locks after 2 minutes in the background, blocks
  screenshots, never backs up tokens), receives encrypted background push notifications via UnifiedPush/ntfy, and checks for signed APK updates
  from GitHub Releases (for local USB installs, use `scripts/install-phone.ps1`).
- **Factory Mode (Overnight):** toggle **Factory (Night)** in Home's quick composer to run Solo or Squad sessions in isolated git worktrees
  with a local **Verification Gate** (`verify_cmd`), **Quiet Night** notifications (suppresses intermediate alerts and sends 1 summary when
  done or capped), **Sleep Safe** caps on each provider's whole 5-hour account quota (`Claude ≤ 65%`, `Neon ≤ 80%`, also counting use outside Tofu), and a **Morning Report** banner in the session.
  Tofu's own tools (specs, memory, tasks, team messages) don't ask for permission, in Factory or Co-Pilot; those that run your project's scripts
  or edit its roles skip the question only in mode `auto`. A task can only be marked done where its work is: a team's
  branch must be merged first, and work in a worktree must be committed.
- **Keep awake:** prevents the host computer from sleeping while agents work or wait on you, releasing 2 minutes after everything is idle
  (**Settings → Power**).

---

## 15. The `tofu` CLI reference

Run in any terminal on the host computer. Sessions and agents accept full IDs or their last 6 characters.

| Command | What it does |
|---|---|
| `tofu start` · `tofu stop` | Start the daemon in the background · stop it (agents keep running) |
| `tofu doctor` | Verify prerequisites, hooks, multiplexer, and paths |
| `tofu integrate` · `tofu integrate --remove` | Connect or remove observe-only hooks & statuslines for agents |
| `tofu new <project> [agent] [--title T]` | Start a new session, optionally with a first agent |
| `tofu add <session> <agent> [--task T] [--worktree W] [--warn %] [--stop %]` | Add an agent to a session |
| `tofu ls [-a]` | List live sessions (`-a`: include history) |
| `tofu attach <agent>` | Attach directly to an agent's real multiplexer terminal |
| `tofu end <session>` · `tofu rm <session>` | End a session · delete an ended session from history |
| `tofu usage` | Subscription windows and running tasks (or current agent's budget) |
| `tofu team` | Show team roster, shared board notes, context %, tokens, and handoffs |
| `tofu team ask [--fresh\|--continue] [--worktree W] [--file PATH\|-] <role\|agent> "<task>"` | Hand a task to a direct report |
| `tofu team wait <id...> [--any] [--timeout S] [--full]` | Wait for one or more handoffs and print changed files & replies |
| `tofu team diff [id\|agent\|wt] [path]` | Inspect git diff (or non-git disk snapshot changes) |
| `tofu team verify <id>` | Run the project's checks where a finished task was done |
| `tofu team merge <id\|agent\|wt> [--remove] [--skip-checks]` | Merge a worker's committed branch into main, in turn and checked together with main |
| `tofu team note "<text>"` · `tofu team note rm <id>` | Pin or remove a shared note on the team board |
| `tofu team msg <role\|all> "<text>"` · `tofu team inbox [--all]` | Send a non-blocking async mailbox message · read unread (or all) mailbox messages |
| `tofu team clear <agent>` · `cancel <id>` · `stop <agent>` | Clear an idle worker's context · cancel an open handoff · stop an agent |
| `tofu team start <blueprint> [--reason "..."]` · `tofu team disband` | Activate a saved blueprint as a temporary team on a solo session · disband it back to solo |
| `tofu mem search "<q>"` · `list` · `add [--topic t] "<t>" "<b>"` · `rm <id>` | Persistent SQLite FTS5 project memory shared across turns and agents |
| `tofu tasks ready` · `list` · `add` · `claim <id>` · `done <id>` · `block <id>` | Executable Task Graph over `.tofu/cards/` with deterministic local Verification Gates. `done --no-changes`: the task needed no file changes |
| `tofu mcp` | Local stdio MCP server exposing memory, tasks, and mailbox (`mem_search`, `mem_save`, `task_*`, `team_msg`) |
| `tofu project ls` · `add <path>` · `rm <slug>` | Manage registered projects (never deletes files on disk) |
| `tofu init` · `tofu layout` · `tofu restore` | Initialize `.tofu/` board, save session layout, or restore on another PC |
| `tofu pair` | Generate a one-time 5-minute pairing link |
| `tofu devices [revoke <id>]` | List or revoke paired devices |
| `tofu token [rotate]` | Show or rotate this computer's local-only key |
| `tofu version` | Print the Tofu version |

---

## 16. Security & Troubleshooting

### Security in plain words
- Tofu never reads, copies, or proxies agent credentials and never calls AI model APIs.
- The daemon binds `127.0.0.1` only. Remote access goes solely through `tailscale serve` and enforces your Tailscale owner login. Never use
  `tailscale funnel` (public internet); Tofu rejects funnel traffic anyway.
- Every paired device has its own revocable token. Lost a phone? Revoke it in **Settings → Pair another device** or `tofu devices revoke`.

### Quick troubleshooting

| What you see | What to do |
|---|---|
| **Can't reach** / computer offline | Check the PC is on, Tofu/daemon is running, Tailscale is connected on both devices, and `tailscale serve --bg 47800` was run. |
| **Token rejected: pair again** | The device was revoked or reset. Forget the computer in Settings and pair with a fresh code. |
| **That code was used or has expired** | Codes are single-use and valid for 5 minutes — generate a new one. |
| An agent only shows "Open terminal" (no chat) | Run `tofu integrate` on that host and start a fresh agent. (Shell always uses terminal view.) |
| `psmux` missing on Windows | Run `winget install marlocarlo.psmux` and restart Tofu. |
| No phone notifications | Check **Settings → This phone → Notifications**, verify ntfy is installed & unrestricted (Xiaomi: section 14), and send a test. |
| Something else | Run `tofu doctor` and check `%LOCALAPPDATA%\tofu\daemon.log`. |

### Where Tofu keeps its data
- Config and local key: `%APPDATA%\tofu\` (`config.toml`, `token`).
- Database and logs: `%LOCALAPPDATA%\tofu\tofu.db`, `daemon.log`.
- Project board, roadmap, blueprints, and layout: `.tofu/` inside each project.
