# ADR 0050: Tofu's own tools don't ask for permission

- **Status:** accepted
- **Date:** 2026-12-30

## Context
Outside Factory, Antigravity asked before every Tofu MCP tool: 18 times in one small Co-Pilot run, for things like reading a spec or sending a
message to a teammate. Claude could ask too, depending on its mode. The owner asked for it to be seamless.

## Decision
- In **every** session, agents started by Tofu use Tofu's own tools without asking (this widens ADR 0047, which did it in Factory only).
- What runs the project's scripts or writes its role files (`task_done`, `project_check`, `team_merge`, `team_role`) does so only in mode `auto`.
  In other modes the agent still asks.
- **Antigravity:** Tofu answers the request, once each, if the server is `tofu` or `tofu_<8 hex>` and the tool is on the list.
- **Claude:** it is started with its own `--allowedTools` flag, naming the same MCP tools and the matching `tofu …` commands. No config file is
  written, and the user's deny rules still win. Not sent in mode `bypass`, which asks nothing.
- `team_compose` is on the list because Tofu shows its own card for it.

## Consequences
- Two teams of Claude Haiku and Gemini Helium, one in the default mode and one in `auto`, wrote a spec, a note and a memory, handed out work and
  sent messages with no approval by hand.
- Everything else an agent does asks as before: files, shell commands, other MCP servers. So do Tofu's own cards, such as a handoff to Claude
  without Automatic.
- Agents started outside Tofu are not affected. Running Claude agents get the flag when they are started again.
- Codex and OpenCode keep their own rules.
