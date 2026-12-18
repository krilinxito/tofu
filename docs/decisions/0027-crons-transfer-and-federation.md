# 0027: User-scheduled crons, project transfer, and cross-device orchestra federation

## Status
Accepted (DESIGN v0.22). Amends ADR 0024 and ADR 0025; extends DESIGN §20.

## Context
Users running Tofu across more than one machine (for example a laptop, a desktop with a GPU or Adobe tools, and a phone)
want three things that build on the single-daemon architecture (ADR 0005, ADR 0013, ADR 0024, ADR 0025):

1. **Scheduled runs** on a machine the user leaves on (e.g. a morning repo summary or nightly check) without writing
   OS-specific Task Scheduler or cron wrappers by hand.
2. **Moving or copying a project** from one paired device to another over Tailscale without manually zipping folders or
   accidentally copying secrets.
3. **Cross-device teams (orchestras)** where a local orchestrator delegates a role to a different paired machine (for
   instance a GPU desktop or a device with specialized tools), while keeping Tofu's zero-peer-trust model intact.

Each of these touches a boundary in DESIGN §20 or ADR 0005 and needs explicit limits so Tofu stays a window rather than
an autonomous harness or a peer-to-peer daemon mesh.

## Decision

### 1. User-scheduled crons (extends DESIGN §20)
- A user may schedule a session or prompt on a local daemon using a cron expression they explicitly configure and can
  pause, edit, or delete at any time.
- **Only while powered on:** schedules fire only while the daemon is already running; missed runs while the machine is
  asleep or off are skipped (no wake-on-LAN, no catch-up bursts).
- **No autonomous retries or loops:** each scheduled trigger types the user's configured prompt once, exactly as if the
  user sent it. Tofu never retries a failed run, never loops on an agent's output, and never evaluates agent replies to
  decide what to run next.
- **Explicit §20 extension:** DESIGN §20 rule 3 ("Tofu types into an agent only what a person, or the orchestrator or a
  lead a person put in the team's chart, wrote") explicitly permits a prompt the user authored and placed on a schedule,
  through the agent's normal interactive input. Still forbidden: headless `-p` / SDK modes, agent credentials, model
  APIs, injected prompts/tools, and autonomous retry loops.

### 2. Client-mediated project transfer over Tailscale
- Consistent with ADR 0005 and ADR 0013, **daemons never talk to each other and never store peer tokens or credentials**.
  The user's authenticated client (desktop or phone) streams the project archive from the source daemon and uploads it to
  the target daemon over Tailscale.
- **Secrets are always skipped:** transfer filters exclude secret and credential material (such as `.env*`, private keys,
  agent auth files, and local build/dependency caches like `node_modules` or `.git` credential helpers) so secrets never
  leave a device during transfer.
- **Strict `$HOME` path guard:** destination directories on the target daemon follow the folder-picker boundary (ADR 0006):
  only paths inside the user's home directory, no `..` traversal, no symlinks escaping the target root, and hidden
  top-level folders refused.

### 3. Client-relayed cross-device Orchestra handoffs
- A team member (`store.Member`) gains an optional `device` field naming a target device or device tag (e.g. `"pc"`,
  `"pc-gpu"`, `"gpu"`), validated to `^[a-z0-9][a-z0-9._-]{0,39}$`. Empty, matching the local daemon's configured device
  name, or matching any of the daemon's configured `tags` (case-insensitive) means local execution; anything else is a
  remote role.
- When checking a team (`checkTeam`), local agent-kind availability is verified only for roles that run on the local
  daemon, so a team may include remote roles using agents or hardware the local machine does not have.
- **Zero peer token storage in daemons:** when a lead delegates to a remote role via `tofu team ask`, the local daemon
  never connects to the remote daemon and holds no peer credentials. Instead, it marks the handoff `state = "remote"`
  with `device` set (respecting the role's `max` concurrency limit) and publishes an update event.
- **Preserves approval rules:** a handoff to a remote Claude role still enters `state = "approval"` when `claude_auto` is
  off; it moves to `"remote"` only after the user approves it, and relay updates are refused while approval is pending.
- **Client relay loop:** the user's client — already authenticated to both paired daemons — sees `"remote"` handoffs,
  dispatches the task (with the role's brief on first start) to the matching remote daemon over Tailscale, and reports
  progress (`starting`, `sent`, `working`, `needs_input`, `done`, `ended`, `refused`), remote session/agent IDs, and the
  final clipped reply back to the origin daemon via `RelayHandoff`. `tofu team wait` on the origin daemon unblocks with
  that remote reply once the handoff completes.

## Consequences
- Daemons remain completely isolated from one another: compromising one daemon yields no credentials to reach another
  paired device.
- Cross-device handoffs and project transfers require an active client connected to both daemons over Tailscale; if the
  client or target device is offline, a remote handoff waits in `"remote"` state until relayed or stopped.
- DESIGN §20 rule 3 accommodates user-authored scheduled prompts while preserving the hard ban on autonomous retries,
  loops, credential access, and non-interactive agent modes.
- Existing single-device teams and blueprints are unaffected (`device` is omitted when empty).
