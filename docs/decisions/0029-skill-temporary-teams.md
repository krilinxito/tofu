# 0029: Native Skills replace Recipes, with Create Skill and temporary Blueprint teams

## Status
Accepted (DESIGN v0.24). Amends ADR 0025 and ADR 0027.

## Context
Having separate **Recipes** alongside **Skills** (Extensions, ADR 0013), **Blueprints** (ADR 0025), and **Crons** (ADR 0027)
created unnecessary overlap: Skills are already the agents' native reusable workflows with natural-language trigger
descriptions and manual `/skill` invocation, while Crons cover scheduled runs. At the same time, users want an easy way
to create new skills interactively with one of their own agents and optionally let a skill spin up one of their saved
Blueprints as a temporary Orchestra during a solo session.

## Decision
1. **Skills instead of Recipes in the UI.** The Automation view is simplified to **Crons** only. Installed skills of
   the current agent appear in the chat composer's `/` command palette and slash autocomplete (filling `/<skill> ` for
   manual sending). Existing `/recipes` daemon endpoints remain harmlessly intact for backwards compatibility.
2. **Interactive `+ Create skill` flow in Extensions.** Clicking **Create skill** opens a picker (device, Claude or
   Antigravity + model/effort, optional Blueprint to attach, optional short idea) and launches a normal interactive
   Tofu session with a visible starter message. The agent interviews the user and writes the native `SKILL.md` into the
   official skills folder (`~/.claude/skills/<slug>/SKILL.md` or `~/.gemini/config/skills/<slug>/SKILL.md`) after user
   approval. Tofu never calls model APIs or injects hidden prompts (DESIGN §20).
3. **Temporary Blueprint teams (`tofu team start` / `tofu team disband`).** Every coding agent started by Tofu receives
   a session-scoped `TOFU_TEAM_KEY`. A live solo agent can call `tofu team start "<blueprint>" [--reason "..."]` to
   activate a saved device or project blueprint on its session, becoming the orchestrator for that task, and
   `tofu team disband` to stop the temporary workers and return the session to solo mode (keeping its main conversation).
4. **Confirmation by default, optional auto-start.** By default (`settings.teams.auto_start = false`), `tofu team start`
   creates a pending `TeamRequest` on the session (shown in `SessionView` and `Inbox`) and waits for the user to click
   **Approve**, **Always allow**, or **Decline**. Enabling `teams.auto_start` (via Settings → Teams or **Always allow**)
   lets solo agents activate saved blueprints immediately. `claude_auto` is always `false` on temporary teams so tasks
   for Claude worker roles still wait for user approval, and per-role/device 5-hour budgets still apply.

## Consequences
- Users keep only three clear concepts: **Blueprints** (team charts), **Skills** (reusable workflows with natural-language
  triggers + optional temporary orchestra), and **Crons** (scheduled runs).
- Temporary teams cannot be disbanded when a session was started as a permanent orchestra, and saving a temporary team
  as a blueprint strips the `temporary` flag.
