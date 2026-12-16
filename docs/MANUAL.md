# Tofu user manual

How to use Tofu day to day. For installing it on a computer, see [INSTALL.md](INSTALL.md). How it is built is in
[DESIGN.md](DESIGN.md); you don't need that to use it.

---

## 1. What Tofu is, in one minute

Tofu lets you run coding agents (Claude Code and Antigravity CLI, `agy`) on your computers and watch and control them from anywhere: the same
computer, your laptop or your phone.

- The agents are the **real CLIs**, running in real terminals. Tofu doesn't change them, doesn't log in for them and doesn't talk to Anthropic
  or Google. It is a window onto them.
- The terminals live inside a **multiplexer** (psmux on Windows). That's why an agent keeps running when you close Tofu, restart the app or
  lose the network.
- Each computer that runs agents has a small background program, the **daemon** (`tofu.exe`). The app, the browser and the phone talk to it.
- From other devices you reach it through **Tailscale**, your private network. Nothing is open to the internet.

### The words Tofu uses

| Word | What it is |
|---|---|
| **Computer** (or device) | A machine with the Tofu daemon: your PC, your laptop. Each runs its own agents. |
| **Project** | A folder on a computer, usually a git repository. |
| **Session** | One piece of work, shown like a chat. It holds one or more agents. |
| **Agent** | One running `claude`, `agy` or plain shell, in its own terminal. |
| **Subagent** | A helper an agent starts by itself. Tofu shows it (status, what it did) but you can't type to it. |
| **Paired device** | A phone, browser or computer that may control a computer's agents. Each has its own key. |

---

## 2. First steps

1. Install Tofu on each computer that will run agents ([INSTALL.md](INSTALL.md)), including `tofu integrate` (so agents report what they're
   doing) and `tailscale serve --bg 47800` (so your other devices can reach it).
2. Open the Tofu app. It starts the daemon by itself and shows that computer at once: no pairing needed on the computer itself.
3. Pair your other devices (section 3).
4. Start a session (section 4).

---

## 3. Pairing devices

Pairing gives a device its own key to one computer. You pair each device with each computer you want to control from it.

### Pair a phone or another computer

1. On the computer, open **Settings → Pair another device** and press **Show pairing code**. If you have several computers, pick which one
   first. (In a terminal: `tofu pair` does the same.)
2. A QR code and a link appear, with a countdown.
   - **Phone with the Tofu app:** Settings (or the first screen) → **Scan the code**.
   - **Another computer:** **Copy link** and paste it in that computer's Tofu, **Settings → Devices → Paste a pairing link → Add**.
   - **A browser:** open the link in it.
3. Done: it says "Paired with …".

Things to know:

- **A code works once, for 5 minutes.** Used, expired or mistyped, it is refused; just make a new one. After 10 wrong codes in a minute the
  computer refuses for the rest of that minute.
- **Only your own devices can use it.** From the network, the computer accepts it only from your own Tailscale account, so a leaked code isn't
  enough on its own. Still, show it only to your own devices.
- Both devices must be on Tailscale, signed in to the same account.
- To see your computers from both sides, pair in both directions (PC → laptop and laptop → PC).
- **Settings → Devices** also lists your other computers that run Tofu (found through Tailscale). That only shows them: you still need their
  pairing link.

### See, rename and revoke paired devices

Under **Pair another device**, Tofu lists every device paired with the computer you picked, with when it was paired and last used. "This
device" marks the one you're holding.

- The pencil renames it.
- The ✕ **revokes** it: its key stops working at once, its open screens and terminals close within seconds, its file links stop working and
  its phone stops getting notifications. No other device is affected.
- In a terminal: `tofu devices` lists them, `tofu devices revoke <id>` revokes one.

**Lost your phone?** From any other paired device (or with `tofu devices revoke` on the computer), revoke the phone. Nothing else needs to change.

**Forgetting a computer** (the ✕ in Settings → Devices) also revokes this device on that computer.

### "Paired the old way: pair this device again"

Before version 0.14, every device shared the computer's master key. That key now only works on the computer itself. A device paired before
0.14 shows this message: forget that computer on the device and pair it again with a new code.

### The computer's own key

The computer has one key of its own, used only by the Tofu app and the `tofu` command on that same computer. It never works from another
device. `tofu token rotate` replaces it (useful if you think it leaked); the app picks up the new one when it reconnects.

---

## 4. Sessions and agents

### Start a session

Press **New session** (the + at the top):

1. **Runs on:** which computer. Only online computers can be picked.
2. **Project:** a folder on that computer. **New project…** creates a folder (optionally with `git init`) or registers one that exists;
   the folder picker browses your home folder, or paste a full path. In the desktop app, **Choose a folder…** opens Windows' own folder
   picker for a project on this computer. The built-in **Scratch** project is for quick chats.
3. **How it works:** **Solo** or **Orchestra** (below).
4. **Solo:** pick Claude, agy or a shell. For each agent, its **Model** and **Effort** ("Default" leaves the agent's own), and for agy its
   **Permissions** (asks first, accepts edits, auto, plans only). Optionally a first message that Tofu types in once the agent is ready, and a title.
   agy lists each effort of a model as a model of its own (Gemini 4 Neon (High), (XHigh)…): Tofu shows it once, as **Gemini 4 Neon**, and
   its **Effort** picks the right one. Models without efforts of their own, and Claude's, take the effort as it is.

The session opens and the agent starts in its own terminal on that computer. Its tab shows the model and effort it really runs on, as the
agent reports them.

### Orchestra: a team that works on its own

In an orchestra, one agent, the **orchestrator**, splits your goal into tasks and hands them to the rest of its team. Start from a
template (**Claude leads, Neon builds**, **Architect, designer and workers**, **Neon leads, Opus reviews**) or one of your **blueprints**,
and change it as you like. The org chart is a graph:

- the orchestrator on top: Claude or agy, its model and effort;
- up to 7 **roles**, each with a name (worker, designer, reviewer, tests…), an agent, a model and effort, how many may work
  **at once** (up to 4), and **what it does** in a few words;
- each role **reports to** the orchestrator or to another role, its **lead**, up to 4 levels down. A lead hands tasks only to the roles
  under it; roles under the same lead work at the same time;
- each role, the orchestrator too, can have **instructions** (how it should work, what it must know) and **may use subagents** or not.

Click a card to edit it below the graph. Drag a card to move it; drag the dot under a card onto another card to make that one report to
it; **Tidy** lines the chart up as a tree. On the phone the chart is an indented list, and **Reports to** sets the lead.
**What a new <role> gets before its first task** shows the brief Tofu types into each new agent of that role, just before its first
task: who its lead is, your instructions, whether it may use subagents and, for a lead, its own team and the commands.

**Plan first:** the orchestrator first asks you questions, one at a time in Tofu's usual question view, until the architecture is
settled; it writes the plan down and waits for your OK before handing out work. The Team panel flags it with **asks you**.

The **goal** is optional: without one, the orchestrator starts by asking you what it is. **What the orchestrator gets** shows its first
message: your goal, its instructions, the roles under it, and the `tofu team` commands it uses to hand out tasks and wait for the
answers. It keeps going until the goal is done.

**Blueprints** keep a team's architecture to use again: the roles, who reports to whom, their instructions, where they sit in the graph
and Plan first. They hold no goal and no project. **Save as blueprint** keeps one on this computer; once you start from one, you can
**Save changes**, rename it or delete it. The folder button puts it in the project, as `.tofu/blueprints/<name>.json`, so it travels
with git and every computer that opens the project lists it under **In this project**. Whether tasks for Claude agents ask first is
chosen each time, not saved.

**Tasks for Claude agents:** with **Ask me first** (the default), a task for a Claude agent waits for you: the **Team** panel shows it with
**Send**, **Edit** and **Don't send**, and you get a notification, also on the phone. **Automatic** sends them without asking. Anthropic's
terms limit automated use of a subscription, so that choice is yours and at your own risk. Tasks for agy agents always go straight through.

The **Team** panel above the tabs shows the org chart with each role's agents (a dot per agent; click it, or the role, to open its tab).
A role whose agent asks you something says **asks you**: click it to answer in that tab. A role with tasks waiting for you says
**to approve**. Below the chart are the subagents at work in the team (click one to read it) and the latest tasks with their state:
starting, sent, working, done, needs you. An approval card says which lead sent the task, and shows the role's brief when the task
starts a new agent. Each agent's tab carries its role. On the phone the panel starts folded and the chart is an indented list.
While the orchestrator waits for an answer (`tofu team wait`), it shows **Waiting for Frontend** (or whichever role) with a hollow blue dot
instead of the working cat: it isn't doing anything itself.

If the daemon restarts, the agents keep running but the list of tasks handed out starts empty again.

### The sidebar

On top, what **runs**, grouped by project. The **+** next to a project starts a new session in it; its name opens it in **Projects**.
Below, **History**: ended sessions, newest first, to pick one up again. **Show more** lists older ones.

### Projects

**Projects** (bottom of the sidebar) lists each computer's projects, with how many sessions run in each. A project opens on its
**Sessions**: **New session**, what runs, then its history. **Files** and **Board** are next to it.

A project you don't use right now can be **archived** (the box icon on its row; Scratch too). It moves to **Archived** at the bottom of the list,
leaves New session and the sidebar's history, and nothing is deleted. Bring it back with the same button, or by starting a session in it.

### The chat view and the terminal

Each agent shows as a chat, built from the agent's own conversation log:

- Your messages and the agent's replies. What happens between them (files read, commands run, edits) is folded into one line; tap it to see the
  command, the diff or the output.
- **Goal and steps**, when the agent keeps a plan, stay in view on top.
- Images the agent opened or you sent show as thumbnails.
- **Open terminal** switches to the real terminal, where you can type anything, exactly like in your own terminal. Switch back any time.

The chat needs the agent to report to Tofu (`tofu integrate`). If an agent never reports, Tofu says so after 20 seconds and offers the terminal.

### Talk to it

- Type in the box and **Send**. Tofu types your message into the agent, line breaks included.
- **When the agent asks something** (a permission, a plan to approve, a question with options), the question replaces the message box, with
  its options as buttons. Tofu answers only if the screen still shows the same question.
- **Stop** (or Esc on the desktop) interrupts the agent, like pressing Escape in its terminal.

### More agents in one session

**Add agent** (the + at the end of the tabs) puts another agent in the same session, for example one on the frontend and one on the backend.
Each agent is a tab, like in a browser: its dot shows what it's doing, and a tab whose agent needs you turns amber and says **Needs you** even
while you look at another one. Click a tab to show that agent; on the desktop **Alt+1…9** picks one (9 = the last), the arrow keys move along
the tabs, and in the desktop app **Ctrl+Tab** goes to the next. Tofu remembers which tab you had open in each session. The × on a tab stops
that agent. Each agent can get:

- a first message (its task),
- its own **worktree**: a separate copy of the repository on its own branch `tofu/<name>`, inside `.tofu/worktrees/<name>`, so two agents don't
  edit the same files. It needs a project whose folder is the top of a git repository; one you ran `git init` in after adding it
  counts too,
- its own budget (section 8).

In a Solo session Tofu never makes agents talk to each other: you direct each one. For a team that does, see Orchestra above.

### Subagents

When an agent starts helpers of its own, a **Subagents** line shows above its chat ("2 running · 1 done"). It opens by itself while one runs.
Each row is one subagent: its type, its task, how full its **context window** is, and its tokens. Open a row for the details (time, tokens
in, out and from the cache, its share of the 5-hour window) and **Read its conversation**. Next to each agent's tab, the same bar shows the
agent's own context: "Context 6% 58k/1.0M" means its last step read 58 thousand tokens of a window of a million (on the phone, the bar
and the percentage). It turns amber past 60 % and red
past 85 %. A `~` means Tofu guessed the window's size (subagents can run on another model).

**Clear context:** click an agent's context bar (next to its tab, or next to its dot in the Team panel) and **Clear context**. Tofu types the
agent's own `/clear` (Claude Code and agy both have it) after you confirm: the agent starts a new, empty conversation and forgets everything so
far, which can't be undone. Only between its turns. A single subagent can't be cleared: its context lives inside its agent's process, and
clearing the agent ends its subagents too.

### End, resume, history

- **End session** stops all its agents. **Stop agent** (the × on its tab) stops one.
- A session where nothing happened (no agent got a message) is not kept: when it ends it disappears, since there would be nothing to read or
  resume. If its agents quit by themselves, it goes a minute later. Empty sessions already in the history are cleaned up the same way
  when Tofu starts, and every hour.
- Ended sessions stay in the history (30 days by default) with their conversation readable. **Resume** continues the same conversation in a
  new process. **Delete from history** removes it from Tofu; the agent's own log files are never deleted.
- Closing the app, the browser or the phone never stops an agent. Neither does stopping or updating the daemon.

### What the dots and the cat mean

An agent is **working** (blue), **needs you** (waiting for an answer or permission), **idle** (its turn finished), in **error**, needs you to
**sign in** again, **over its budget**, or **ended**. A dot marks a session that finished something you haven't seen yet. A session shows its
most urgent agent.

A hollow blue dot is an agent waiting for its team. A dashed grey dot is a session whose computer doesn't answer.

The cat shows the overall mood: walking = agents working, surprised = something needs you, grumpy = an error or an unreachable computer, sleepy
= nothing running, wink = just paired. The tab title and icon count the agents that need you.

---

## 5. Files

**Files** (in a project or a session) shows the project's tree. Tap a file to view it:

- images, PDFs, audio (with its waveform), video, Markdown (as a page or as text), and any other text file. Others can be downloaded.
- **Edit** opens a small editor for quick changes. If the file changed meanwhile (for example the agent edited it), you choose **Keep mine** or
  **Use theirs**.
- Files on screen refresh by themselves when they change.

**Secret files** (`.env*`, `*.pem`, `*.key`) open with every value hidden. You can show one value for 30 seconds, copy it, change it, remove it or
add one, one at a time. Values never leave the computer otherwise.

Tofu only opens files inside your projects, and never the agents' login files.

---

## 6. Board and roadmap

Each project has a **Board**: cards in four columns (todo, doing, review, done), and a **Roadmap** with milestones and their progress. They are
plain files in the project's `.tofu/` folder, so they travel with git to your other computers.

- **New card**: title, milestone, notes. Drag cards between columns on the desktop.
- **Start session from a card**: makes a session named after the card, with an agent that gets the card as its task (optionally in its own
  worktree and with a budget), and moves the card to doing.
- The roadmap is edited as text: `##` headings are milestones, `- [ ]` lines are their items.

---

## 7. Several computers at once

Every paired computer appears in the same lists: sessions from your PC and your laptop side by side, each marked with where it runs. A computer
that is off or unreachable shows as offline with what was last known; that's normal, not an error.

A session on a computer that stops answering (turned off, asleep, out of the network) says **Can't reach <computer>** within about a minute,
with when it was last heard from. Its agents can't be stopped from elsewhere while it's gone: if it is only off the network, they keep working.
- **Try again** asks it right away.
- **End when back**: this app ends the session as soon as it reaches the computer again (if the app is open then). **Don't end it** takes
  that back.
- **Hide here** leaves it out of this app's lists until the computer reports it again.

Each computer keeps its own agents, projects and history. A conversation stays on the computer that ran it.

### Moving a project to another computer

- `tofu init <folder>` sets a repository up for Tofu (`.tofu/` with the board).
- `tofu layout <project>` saves the project's open sessions and their agents to `.tofu/layout.json` (commit it).
- On the other computer, `tofu restore <repo address or folder> --start` clones or updates it, registers it, and opens those sessions again.

---

## 8. Usage and budgets

On a subscription, what matters is how much of the **5-hour window** and the **week** you have used. **Usage** shows:

- **Your subscriptions:** each window's percentage and when it resets.
- **Running now:** each running task's estimated share.
- Past tasks of the last 30 days, and the default budget.

Every agent has a **budget meter** in its header, in % of the 5-hour window. By default it warns at 15 % and stops at 30 %; subagents only warn
(at 5 %). Change it from the meter (it is saved when you leave the field, also by closing the meter), or the defaults under Usage →
**Default budget**. 0 turns a limit off.

- **Warn:** a notification, once.
- **Stop:** Tofu presses Escape once and refuses new messages until you raise the budget. You can still type in the terminal yourself: it's a
  guard rail, not a lock.

The shares are estimates when several agents run at once; with one agent running it is exact.

---

## 9. Extensions: share skills, plugins and MCP servers

**Extensions** (the puzzle icon) compares your agents' user-level skills, MCP servers and Claude plugins across your computers. Pick one and copy
it to another agent or computer; Tofu shows what it will write and asks first. What it replaces is backed up.

- MCP servers are copied **without their secret values**: you type them on the target.
- **Keep on this device only** (for example an MCP that only works on the PC) stops an item from being offered elsewhere.
- Logins, conversations and the agents' other settings are never shared.
- A running agent may need a restart to see a new extension.

---

## 10. Notifications

- **The desktop app** shows Windows notifications from all your paired computers when an agent needs you, fails, or finishes a turn of 30 seconds
  or more, unless Tofu is the window in front. **Settings → This app → Notifications on this computer.**
- **The Tofu phone app:** **Settings → This phone → Notifications**. It needs the free **ntfy** app installed, which delivers them. They're
  encrypted so only your phone can read them. Tap one (or **Open**) to go to the session; **Ignore** dismisses it.
- **Any other phone** (without the Tofu app): **Settings → Notifications → Tell my phone when an agent needs me**, then subscribe in the ntfy app
  to the topic shown and **Send a test**. These pass through the ntfy server, so by default they don't name your sessions; **Show session
  names** adds them. The topic works like a password.

Notifications stay quiet while you are using Tofu on any device, and there's at most one per session at a time.

**On Xiaomi phones:** give ntfy, Tofu and Tailscale **Autostart** and no battery restrictions, and turn **Private DNS** off, or `*.ts.net`
addresses won't resolve.

---

## 11. The phone app

- **It locks.** It asks for your fingerprint or PIN when it opens, and again after 2 minutes in the background. While locked it shows only the
  lock screen and holds no key in memory. Notifications still arrive; tapping one unlocks first.
- **The pairing code** also needs your fingerprint or PIN.
- **No screen lock on the phone:** Tofu won't keep any computer paired. Turn on a PIN, pattern or fingerprint in Android settings.
- **"Pair again" after changing your fingerprints or PIN:** Android throws away the key that protected the list, by design. Pair the computers
  again; nothing is lost on the computers.
- The app's data is never backed up or moved to a new phone, and screenshots of it are blocked.

### Updating the phone app

The app looks for a new version by itself (a toast tells you), or press **Check now** in **Settings → This phone**. With one out, press
**Download**: your browser downloads it, and opening the file installs it over the app. Your computers stay paired. The first time, Android asks
you to allow installing apps from your browser.

Android only accepts an update signed with the same key as the app you have, so nobody else can slip in a different app this way.

---

## 12. Keeping the computer awake

While an agent is working or waiting for you, the computer doesn't go to sleep (the screen may still turn off). It's released 2 minutes after
everything is idle. Turn it off in **Settings → Power**. For a laptop used as a host with the lid closed, set Windows' "When I close the lid" to
"Do nothing"; Tofu doesn't change system settings.

---

## 13. The desktop app

- Closing the window leaves Tofu in the tray; **Quit** closes the app, never the daemon or the agents.
- **Settings → This app:** notifications, **Open when you sign in**, the version, and **Update and restart** when there's a new one. Tofu checks
  for updates on its own; agents keep running through an update.

---

## 14. The `tofu` command

Run it in a terminal on the computer. Sessions and agents accept their full id or its last 6 characters.

| Command | What it does |
|---|---|
| `tofu start` · `tofu stop` | start the daemon in the background · stop it (agents keep running) |
| `tofu doctor` | checks that everything Tofu needs is in place |
| `tofu integrate` · `tofu integrate --remove` | let agents report to Tofu · undo it (before uninstalling) |
| `tofu new <project> [agent] [--title T]` | new session, optionally with a first agent |
| `tofu add <session> <agent> [--task T] [--worktree NAME] [--warn %] [--stop %]` | add an agent to a session |
| `tofu ls [-a]` | sessions and their agents (`-a`: with history) |
| `tofu attach <agent>` | open an agent's terminal right here (detach with the multiplexer's keys) |
| `tofu end <session>` · `tofu rm <session>` | stop all its agents · delete it from history |
| `tofu usage` | subscription windows and tasks; run by an agent, its own budget |
| `tofu team` · `ask <role> <task>` · `wait <id>` · `stop <agent>` | run by the orchestrator or a lead of a team: the team, hand out a task to a role under it, wait for its answer, stop an agent |
| `tofu project ls` · `add <path>` · `rm <slug>` | projects (removing never deletes files) |
| `tofu init` · `tofu layout` · `tofu restore` | set up, save and restore a project across computers (section 7) |
| `tofu pair` | print a one-time pairing link |
| `tofu devices [revoke <id>]` | paired devices, or revoke one |
| `tofu token [rotate]` | this computer's own key (only for this computer), or replace it |
| `tofu version` | the version |

---

## 15. Security, in plain words

- Tofu never reads, copies or sends your agents' logins, and never calls AI services itself.
- The daemon listens only on the computer itself. Other devices reach it only through `tailscale serve`, and only from your own Tailscale
  account. **Don't use `tailscale funnel` for Tofu:** funnel publishes to the internet. Tofu refuses those requests, but there's no reason to
  expose it. `tailscale funnel status` should show nothing for port 47800.
- Each paired device has its own key; revoke any device you no longer use or lost.
- If you think a key leaked: revoke that device, or `tofu token rotate` for the computer's own key.

---

## 16. When something doesn't work

| What you see | What to do |
|---|---|
| **Can't reach** / a computer shows offline | Is the computer on and the Tofu app (or `tofu start`) running? Is Tailscale on, on both devices? Was `tailscale serve --bg 47800` run on the computer? |
| **Token rejected: pair again** | That device was revoked, or the computer was reset. Forget the computer and pair again. |
| **Paired the old way: pair this device again** | See section 3. |
| **That code was used or has expired** | Make a new code; it lasts 5 minutes and works once. |
| **Only pairs devices of its owner's Tailscale account** | The device is on Tailscale with another account, or as a shared or tagged device. Sign it in to your account. |
| An agent shows no chat, only "open the terminal" | Run `tofu integrate` on that computer and start the agent again. |
| The app says psmux is missing | `winget install marlocarlo.psmux`, then open Tofu again. |
| No notifications on the phone | Check This phone is on, ntfy is installed and allowed to run in the background (Xiaomi: section 10), and send a test. |
| The phone keeps asking to pair again | Turn on a screen lock; without one, Tofu keeps nothing. |
| Something else | `tofu doctor` on the computer; the log is `daemon.log` in Tofu's data folder (`%LOCALAPPDATA%\tofu`). |

### Where Tofu keeps things

- Settings and the computer's own key: `%APPDATA%\tofu\` (`config.toml`, `token`).
- Sessions, history, paired devices: `%LOCALAPPDATA%\tofu\tofu.db`, and the log `daemon.log`.
- A project's board, roadmap and layout: `.tofu/` in the project, in git.
