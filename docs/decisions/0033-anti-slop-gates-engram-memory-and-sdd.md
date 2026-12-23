# ADR 0033: Mechanical Anti-Slop Gates, Engram v2 Memory, Lightweight SDD, and Context Rot Guard

- **Status:** Accepted (v0.27.0)
- **Date:** 2026-12-22
- **Related:** ADR 0013 (Extension sharing), ADR 0024–0028 (Orchestra), ADR 0031 (vNext Memory, Task Graph, Factory Mode), DESIGN §20 ("Window, not a harness")

## Context

After auditing Tofu's actual runtime orchestration and token efficiency against best-in-class community workflows (Gentleman Programming's **Engram** persistent memory and `agent-teams-lite` spec-driven flow, and Lauren Tan's *"Code over Prose"* / anti-slop verification discipline), we identified four real backend & workflow gaps:

1. **Duplicate / bloated project memory:** `tofu mem add` only appended new rows, letting evolving decisions accumulate contradictory entries, while `tofu mem search` / `mem_search` printed full bodies for every hit — wasting context tokens on irrelevant results.
2. **Prose-only scope & quality enforcement:** Role `owns` paths were only mentioned in natural-language briefs; nothing mechanically verified `git diff` against `owns`, blocked merge-conflict markers, or flagged obvious added-line slop (debug prints, new `TODO`/`FIXME`, or huge diffs). Worse, `tofu team diff` dumped full unified patches by default.
3. **No lightweight structured spec layer:** Multi-step features lived either in chat prose or unstructured board notes instead of versioned project contracts in `.tofu/specs/` that both coders and reviewers can read cleanly.
4. **Silent context rot & manual quality hygiene:** Agents past 60% context degrade silently unless the user notices the small meter; `design-code` coders retained stale history across tasks by default; and users lacked a built-in opt-in anti-slop engineering skill or verifier role preset.

## Decision

Implement a four-part **Anti-Slop & Token Diet** upgrade while strictly preserving Tofu's *"window, not a harness"* boundary (no hidden prompt injection, observe-only agent hooks, zero credential touching):

### 1. Engram v2 Memory (`topic_key` upsert + progressive disclosure)
- Extend SQLite `memories` table with `topic_key TEXT NOT NULL DEFAULT ''` and `revisions INTEGER NOT NULL DEFAULT 1`, plus unique partial index `memories_project_key` on `(project_id, topic_key) WHERE topic_key != ''`.
- `NormalizeMemoryKey` turns keys like `"Auth / JWT Strategy"` into stable hierarchical slugs (`"auth/jwt-strategy"`).
- `UpsertMemory` updates an existing project memory in place and increments `revisions` when `topic_key` matches, avoiding contradictory duplicates.
- `GetMemory(ctx, projectID, ref)` and `DeleteMemory` resolve by exact ID or normalized `topic_key`; exposed via `GET /api/v1/projects/{p}/memories/{id}`, `GET /internal/mem/{id}`, `tofu mem get <id|key>`, and MCP tool `mem_get`.
- `tofu mem search`, `tofu mem list`, and MCP `mem_search` return a compact progressive-disclosure index (ID, key, revision, topic, title, ~120-char snippet) by default; full bodies require `--full` / `full: true` or `tofu mem get`.

### 2. Mechanical Scope & Anti-Slop Diff Gate + Compact `tofu team diff`
- Add `daemon/internal/board/slop.go` (`CheckDiffGate`, `AnalyzeDiff`) inspecting real `git diff` output (working tree vs `HEAD` or `tofu/*` worktree branch vs base):
  - **Hard blockers:** modified files outside the role's configured `owns` prefixes (excluding `.tofu/`) and added merge-conflict markers (`<<<<<<<`, `>>>>>>>`).
  - **Soft anti-slop warnings:** added debug statements (`console.log`, `fmt.Println`, `dbg!`, `debugger`, `print(`) in non-test source files, newly introduced `TODO:`/`FIXME:`/`XXX:`, and oversized diffs (> 20 files or > 900 added lines).
- Wire `board.CompleteWithScope` into `POST /internal/tasks/{id}/done`: hard blockers reject `done` before running `verify_cmd` and increment `attempts`; soft warnings print cleanly alongside the diffstat.
- Wire `CheckDiffGate` into `Registry.WaitMany` on `HandDone` handoffs, storing alerts on `Handoff.GateAlerts` (`gate_alerts`), printing them in `tofu team wait`, and surfacing them as compact hanko badges in `TeamBar.svelte`.
- Default `tofu team diff` to compact `--stat`; full unified patches print only when `--full` or an explicit `[path]` is passed.

### 3. Lightweight Spec-Driven Contracts (`.tofu/specs/`)
- Add `daemon/internal/board/specs.go` managing `.tofu/specs/<slug>.md` with strict slug validation (`^[a-z0-9][a-z0-9-]{0,47}$`) and symlink refusal (AGENTS.md Rule 5).
- Expose REST endpoints (`GET/PUT/DELETE /api/v1/projects/{p}/specs/...`), internal endpoints (`/internal/specs/...`), CLI (`tofu spec list|get|write`), MCP tool `spec_read`, and a **Specs** tab inside `MemoryPanel.svelte` with a 4-section template (`Goal`, `Out of Scope`, `Contracts & Files`, `Verification Criteria`).

### 4. Context Rot Guard, Bundled Skill v3 & Opt-In `anti-slop` Skill / Verifier Preset
- Add a calm, dismissible **Context Rot Guard** banner in `SessionView.svelte` when an active coding agent reaches `>= 60%` context (escalating visually at `>= 80%`) with 1-click **Save & `/clear`** (upserting via `--key`) and **`/clear`**.
- Upgrade the bundled `tofu` skill to `v3` documenting Engram v2, `.tofu/specs/`, mechanical diff gates, compact `team diff`, and all 8 `tofu mcp` tools.
- Add the built-in **Anti-Slop Verifier** role preset (`web/src/lib/roles.ts`) and enable `fresh: true` by default on the `coder` role in the `design-code` Quick Squad template.
- Offer an **explicitly opt-in** `/anti-slop` starter skill in `Extensions.svelte` installed via Tofu's existing confirmed skill writer (`PUT /api/v1/extensions/{agent}/skill/anti-slop`, ADR 0013) — never silently injected.

## Consequences
- **Positive:** Substantially fewer wasted tokens across long sessions and multi-agent squads; real mechanical verification of file ownership and diff cleanliness; versioned project specs readable by humans and agents alike; full compliance with agent terms and Tofu's window-only architecture.
- **Trade-off:** Mechanical diff gates rely on `git` (non-git folders skip diff analysis gracefully without breaking existing snapshot workflows).
