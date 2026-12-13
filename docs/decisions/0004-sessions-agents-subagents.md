# 0004: Project → Session → Agent → Subagent

- **Status:** Accepted
- **Date:** 2026-12-13
- **Changes:** DESIGN §10 (v0.4). Builds on ADR 0002.

## Context

In v0.3 a "session" was one agent process. The user works differently: one piece of work (a "chat") often uses two
agents at once, e.g. Claude Code on the backend and agy on the frontend, and each of them spawns subagents. The UI
should show that structure. The user also wants sessions to feel like chats (a history list) and projects to be real
folders, normally versioned on GitHub.

## Decision

1. **Four levels.** Project (folder) → Session (chat, one or more agents, possibly mixed) → Agent (one process with its
   own multiplexer session, ADR 0002) → Subagent (read-only, spawned inside an agent).
2. **Sessions are history.** A session ends when its last agent ends and stays in history for 30 days
   (`sessions.retention_days`). Adding an agent reopens it. Pruning and delete remove only Tofu's rows, never the agents'
   transcripts. Agents keep a pointer to their own conversation so they can be resumed.
3. **Every session has a project.** A built-in Scratch project (`<data dir>/scratch`) covers quick chats, so agents
   never run in the home directory by default.
4. **Projects are managed in SQLite** from the UI/CLI. `config.toml` entries are imported as `source=config` (to remove
   one, edit the config). Non-git folders are allowed and shown as unversioned (Adobe projects with large binaries).
   The git origin URL is recorded with any credentials stripped. Removing a project never touches its files.
5. **No coordination.** Tofu only groups and displays agents. It never relays messages between them or drives them
   (DESIGN §20). The user directs each agent.

## Consequences

- API: agents nest under sessions (`/sessions/{s}/agents/{a}/…`). Env adds `TOFU_AGENT_ID`. Hooks link to agents.
- Multiplexer names use the agent's id (`tofu-<project>-<aid6>`), so nothing changes at the psmux level.
- The Phase 1 schema was rewritten in place (migration 1) because nothing had shipped yet.
- Subagent tracking depends on hook/statusline/transcript details that are verified in Phase 3/5 (§9.5).
