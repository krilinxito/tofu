# Agent payload samples

Real payloads from throwaway sessions, used by the adapter and state tests. Scrubbed: paths, ids, email and signatures are placeholders.

- Captured 2026-12-13 with Claude Code 2.1.346 and Antigravity CLI 1.5.30 on Windows 11.
- `<Event>.json`: one hook payload. `statusline*.json`: one statusline payload.
- `replay.jsonl`: a whole session in order, `{t_ms, source: hook | statusline, payload}` per line.
- `transcript*.jsonl`: the agents' own logs (for Phase 5). Claude's keep only `user`, `assistant`, `system`, `ai-title` and `queue-operation`
  lines, with long strings cut; the other line types hold private context.
- `claude/transcript-tasks.jsonl`, `claude/transcript-goal.jsonl`, `agy/transcript-steps.jsonl`: a list of steps from start to end, and goals met,
  cleared and impossible (2026-12-14, Claude Code 2.1.347 with `CLAUDE_CODE_ENABLE_TODO_TOOLS=1`, agy 1.5.30). Images replaced by a 1×1 PNG.
- `screen-*.txt`: what the agent's terminal shows (`capture-pane`) with each kind of dialog, and without one (`screen-idle`). For the dialog
  reader (ADR 0008). `-narrow` is a phone-sized terminal. To get permission dialogs, start Claude with `--permission-mode default` and agy
  with `--mode accept-edits`.

To capture again without touching the real config, start the agents with `--settings <file>` (both support it) and, for agy hooks, a
workspace `.agents/hooks.json`. Check the result for personal data before committing.
- Extension sharing (Phase 9, ADR 0013), 2026-12-14, Claude Code 2.1.x and agy 1.5.x: `claude/claude-json-mcp.json` (the `mcpServers` of
  `~/.claude.json` after `claude mcp add-json --scope user`), `agy/mcp_config.json` (after `agy mcp add`), `claude/plugin-list.json`
  (`claude plugin list --json`) and `claude/marketplace-list.json` (`claude plugin marketplace list --json`). Made in a temporary home
  folder with example values; the plugin lists are rewritten with example names.
- `acp/opencode_turn.jsonl`: OpenCode 2.3.0 over `opencode acp` with a free model, 2026-12-30 (ADR 0051): its options, a file written, a shell
  command, a script that lists tools, and what the turn used and cost.
- `acp/codex_turn.jsonl`: Codex CLI 0.180.0 over `codex app-server` with a free plan, 2026-12-30 (ADR 0052): what it sent in one turn, with an MCP
  tool, a command and a changed file, each after asking, and what it used. Paths and ids replaced.
