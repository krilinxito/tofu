# Agent payload samples

Real payloads from throwaway sessions, used by the adapter and state tests. Scrubbed: paths, ids, email and signatures are placeholders.

- Captured 2026-12-13 with Claude Code 2.1.346 and Antigravity CLI 1.5.30 on Windows 11.
- `<Event>.json`: one hook payload. `statusline*.json`: one statusline payload.
- `replay.jsonl`: a whole session in order, `{t_ms, source: hook | statusline, payload}` per line.
- `transcript*.jsonl`: the agents' own logs (for Phase 5). Claude's keep only `user`, `assistant`, `system`, `ai-title` and `queue-operation`
  lines, with long strings cut; the other line types hold private context.

To capture again without touching the real config, start the agents with `--settings <file>` (both support it) and, for agy hooks, a
workspace `.agents/hooks.json`. Check the result for personal data before committing.
