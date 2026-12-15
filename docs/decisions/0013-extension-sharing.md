# 0013: Extension sharing writes only skill folders; MCP servers and plugins go through the agents' own commands

- **Status:** Accepted (Phase 9)
- **Date:** 2026-12-14

## Context

The user wants to pick which skills, MCP servers and plugins their agents and devices share (DESIGN §19.1). Those live in the user's
home folder, outside every project, and AGENTS.md rule 5 keeps file access inside project roots. S11 asks for an exception, approved and
written down before any code. Installing an extension is like installing a program: a skill, MCP server or plugin can run code.

Checked on the PC (Claude Code, agy 1.5.x):

| | Claude Code | agy |
|---|---|---|
| Skills | `~/.claude/skills/<name>/SKILL.md` | `~/.gemini/config/skills/<name>/SKILL.md`; also reads `~/.agents/skills` |
| MCP servers | `mcpServers` in `~/.claude.json`; `claude mcp add-json --scope user <name> <json>` | `~/.gemini/config/mcp_config.json`; `agy mcp add [-e K=V] [-H "K: V"] <name> <command or URL> [args]` |
| Plugins | `claude plugin install <plugin>@<marketplace>` | `agy plugin install <plugin>[@marketplace]`, `agy plugin import` (from Claude) |
| Synced by the agent | `~/.claude/skills/synced`, `~/.claude/plugins/synced` | none seen |

## Decision (the user chose the narrowest of the options offered)

- **Writes:** only a skill's folder, `~/.claude/skills/<name>/` or `~/.gemini/config/skills/<name>/`, `<name>` matching
  `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`. A folder that is there is first moved to Tofu's data folder
  (`backups/skills/<agent>/<name>-<time>`): a copy next to it would load as a second skill.
  Files are checked like any file API path (S5): relative names only, no `..`, no links, regular files only, at most 200 files and 5 MB.
- **MCP servers** are added with `claude mcp add-json --scope user <name> -` (the definition on stdin, so values aren't on a command
  line) and `agy mcp add` (which only takes values as arguments). Claude calls the address `url`, agy `serverUrl`; Tofu translates.
- **Plugins:** Claude to Claude only, with `claude plugin marketplace add` (when the target lacks the marketplace) and
  `claude plugin install --scope user`. agy's plugins are listed, not shared yet: its marketplaces are unverified.
  Tofu never edits `~/.claude.json`, `mcp_config.json` or the plugin folders.
- **Reads:** the skill folders above (`synced` ones are listed as managed by Claude and never offered), the `mcpServers` key of
  `~/.claude.json` only, agy's `mcp_config.json`, and the installed plugin lists. MCP `env` and `headers` values never leave the
  device: only their names are sent, and the user types the values on the target.
- **Nothing installs by itself:** the client shows what will change (files, command, the values it needs) and the user confirms. The
  copy goes through the client, from one daemon to the other (ADR 0005); daemons never talk to each other.
- An item can be marked **only on this device**; it is then not offered to others.
- Never shared: logins, tokens, conversations, other settings, Tofu's own hooks and statusline.

## Consequences

- Tofu runs the agents' management commands (`mcp add`, `plugin install`), not their model loops: allowed by both agents' terms (§20).
- A running agent may need a restart to see a new extension; the UI says so.
- Anything wider (editing JSON configs, other folders) needs asking the user again.
