# ADR 0038 — Deterministic Project Checks (`.tofu/checks/`) & 0-Token Wake-Gate Crons

- **Status:** Accepted (shipped in `v0.30.0`)
- **Date:** 2026-12-29

## Context

Encoding binary pass/fail guardrails (type checks, unit tests, lint rules, asset invariants) as prose in specs or prompts wastes tokens and produces probabilistic enforcement. Similarly, scheduled crons that immediately wake an LLM even when the codebase is green burn subscription quota unnecessarily.

Following the *"Deterministic Shell, Probabilistic Core"* principle:
- Specs (`.tofu/specs/`) define **what** to build.
- Checks (`.tofu/checks/`) enforce binary **pass/fail guardrails** deterministically at 0 tokens.
- Crons run cheap scripts/checks first and wake an agent only when a real issue or diff appears, passing the pre-digested error tail into the initial prompt.

## Decision

1. **Deterministic check suite (`daemon/internal/board/checks.go`):**
   - Projects may place scripts (`*.sh`, `*.ps1`, `*.py`, `*.js`, `*.mjs`) in `<project>/.tofu/checks/`, executed in deterministic lexicographic order (dotfiles and `_`-prefixed helpers ignored).
   - Path safety (AGENTS.md Rule #5): rejects path traversal, symlinks, and NTFS junctions on `.tofu`, `.tofu/checks`, and every script. Enforces per-script timeout (default `120s`, configurable via `# tofu:timeout=<sec>` or `TOFU_CHECK_TIMEOUT`, capped at `600s`).
   - Zero-config by default: absent or empty `.tofu/checks/` passes immediately with 0 checks.
   - Automatic gates: once scripts exist in `.tofu/checks/`, they run automatically in `board.CompleteWithScope` (`tofu tasks done` / MCP `task_done`) and before `Registry.TeamMerge` (`tofu team merge`, overridable only via explicit `--skip-checks`).
   - Exposed via CLI `tofu check [name]`, REST `/api/v1/projects/{p}/checks{,/run}`, MCP tool `project_check`, and the `Checks` tab in `MemoryPanel.svelte`.
2. **Script-First & 0-Token Wake-Gate Crons (`daemon/internal/cron/`):**
   - Crons gain `run_mode`:
     - `wake_gate` (default for new crons in UI): runs `script_cmd` (or `.tofu/checks/` when blank) at 0 tokens and wakes the configured agent/team only when `wake_on` triggers (`nonzero` default, `output`, or `always`). Clean runs log `skipped_clean` at 0 tokens with 0 sessions created; triggered runs inject the exit code and compact output tail into the agent's opening prompt.
     - `script`: runs `script_cmd` (or `.tofu/checks/`) at 0 tokens, never wakes an LLM, records `exit_code`/`duration_ms`/`output_tail`, and pushes a notification on failure (or always if `notify_always` is enabled).
     - `agent`: legacy direct AI launch (kept as DB default for existing stored crons).
   - Cron validation now supports `bypass` (Turbo) and permission modes across `claude`, `agy`, and `codex`.

## Consequences

- Routine verification and nightly sweeps cost 0 subscription tokens when green.
- Agents receive concise, pre-digested error tails on failure instead of spending turns rediscovering broken builds.
- Bundled `tofu` skill updated to `v5` to instruct agents to use `project_check` / `tofu check` and recommend adding `.tofu/checks/` scripts for recurring failures.
