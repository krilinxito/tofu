# ADR 0037 — Hybrid ACP Runtime & Multiplexed Swarms

- **Status:** Accepted (shipped in `v0.30.0`)
- **Date:** 2026-12-29

## Context

Running multi-agent squads (`Claude` + `Antigravity agy` + `OpenCode` + `Codex`) exclusively through PTY terminals (`psmux`/`tmux`) introduces startup overhead (~2–5s per worker), terminal scraping for permission dialogs, `"Trust this folder"` prompts, and a separate OS process per worker. At the same time, Claude Code on subscription plans MUST remain an unmodified interactive CLI inside `psmux`/`tmux` (never `claude -p` or Agent SDK, DESIGN §20), whereas Antigravity (`agy`), OpenCode (`opencode`), and Codex (`codex-acp` / `codex app-server`) expose official structured stdio protocols.

Live verification against `Antigravity ACP Server v1.6.3` (scrubbed fixtures in `docs/samples/acp/`) confirmed:
- `initialize` takes ~0.20s (`protocolVersion: 1`, `loadSession: true`, `resume/close/load`, `_meta.antigravity.systemPrompt.append: true`, `turnUsage: true`).
- Parallel `session/new` calls in a single multiplexed `agy acp --stdio` process complete in ~50 ms per additional worker.
- `session/set_config_option` switches `model`, `thought_level`, and `mode` live in ~20–60 ms.
- `session/request_permission` uses JSON-RPC requests (with string or numeric `id`) carrying explicit `allow_once` / `reject_once` options.
- `mcpServers` accepts per-session stdio MCP entries with `env: [{name, value}]` so each multiplexed session receives its own `TOFU_SESSION_ID` / `TOFU_AGENT_ID` / `TOFU_TEAM_KEY`.

## Decision

1. **Hybrid runtime (`pty` + `acp`):**
   - **Claude Code (`claude`)** always runs in `psmux`/`tmux` interactive PTY.
   - **Antigravity (`agy`)** defaults to multiplexed `agy acp --stdio` (one shared process per daemon for all live `agy` agents).
   - **OpenCode (`opencode acp`)** and **Codex (`codex-acp` or `codex app-server` adapter)** default to ACP and transparently fall back to `psmux`/`tmux` PTY if initialization fails or the binary does not support it.
   - Users can switch `agy`, `opencode`, and `codex` between `ACP` and `Terminal` at any time in Settings (`settings.runtime`).
2. **Zero-dependency Go ACP package (`daemon/internal/acp`):**
   - Multiplexed JSON-RPC 2.0 stdio client (`client.go`), compact `codex app-server` adapter (`codex_appserver.go`) behind a shared `Driver` interface, and `TranscriptWriter` (`transcript.go`) writing canonical `tofu_acp` JSONL into `<dataDir>/acp-transcripts/<agentID>.jsonl` so `transcript.Before/After`, `Progress`, `usage.File`, and `Reader.svelte` work identically for all ACP agents.
3. **Per-session permissions & live config:**
   - Sessions with `mode: "bypass"` (Turbo) auto-approve `session/request_permission` in `< 1 ms` while interactive Co-Pilot sessions in the **same** process surface structured prompts in Tofu's UI (`Question.svelte`) and Web Push.
   - `PATCH /api/v1/sessions/{s}/agents/{a}` accepts `model`, `effort`, and `mode` to hot-switch ACP sessions without restarting or losing context. Toggling Co-Pilot ⇄ Factory automatically switches live ACP agents to Turbo and restores their prior mode on return.
   - `--fresh` / `/clear` resets ACP sessions via `session/close` + `session/new` (~50 ms), preserving `_meta.antigravity.systemPrompt.append` and `mcpServers`.
4. **Quota & Sleep Safe parity:**
   - `usage_update` updates live context meters, `turnUsage` updates per-agent token ledgers, and a globally throttled (`<= 1/60s`) background `agy usage --json` refresh keeps 5h/weekly quota bars, Sleep Safe caps, and Agent Relay accurate.

## Consequences

- Multi-worker swarms (e.g. `Claude Visual + Neon Reviewer + Helium ×3`) launch in milliseconds with a single `agy acp` process, clean role system prompts, and structured Chat/Reader for OpenCode and Codex too.
- Claude Code's compliance posture (DESIGN §20) and immortal `psmux` sessions remain untouched.
