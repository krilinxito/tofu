# 0024: Teams (orchestra mode), and the model and effort of each agent

## Status
Accepted (DESIGN v0.20). Amended by ADR 0025: roles report to leads, and a lead hands tasks to its own reports.

## Context
The user wants sessions where agents work together until a goal is reached: for example Opus as architect and
designer, Gemini Neon (agy) agents writing the code, or the other way round, chosen per session. They also want to
pick each agent's model and effort when starting it.

Until now Tofu's rules forbade this: "never run an agent loop around an agent" (DESIGN §20, rule 3; AGENTS.md rule 1).
That rule was written assuming the agents' terms forbid one agent driving another. Re-reading them (December 2026):

- **Antigravity** (terms §6) allows running the unmodified `agy` "as a tool or subagent of another harness". Forum staff
  confirmed handing it complete tasks is fine. What stays forbidden: its credentials outside the runtime, a modified
  runtime, and using it as a raw model proxy for an external agent loop (routing model turns through it).
- **Anthropic**'s consumer terms forbid accessing the service through "automated or non-human means" unless Anthropic
  allows it. Claude Code driving other agents is ordinary use. A Claude Code session that receives its tasks from
  another agent, with no person looking, is a gray area.

## Decision
1. A session is **Solo** (as before) or an **Orchestra**: an org chart with one orchestrator and 1 to 7 roles under it.
   Each role has an agent kind, a model, an effort, for agy a permission mode, how many may run at once (≤ 4), and
   a short note. It is stored on the session (`sessions.team`, JSON).
2. The orchestrator is an ordinary interactive agent. Its first message is the user's goal plus a brief that names
   the team and the commands. The brief is shown in the New session sheet and can be read before starting. Tofu
   adds nothing behind it: no system prompt, no tool definitions.
3. The orchestrator delegates with `tofu team ask <role> "<task>"`, `tofu team wait <id>`, `tofu team` and
   `tofu team stop <agent>`. Tofu types the task into an idle agent of that role, starting one if the role has room,
   exactly as the user would. `wait` returns that agent's last answer from its transcript. Tofu never writes to an
   agent on its own, retries nothing, and starts nothing the orchestrator did not ask for.
4. **Handoffs to Claude agents wait for the user's approval** by default. The user sees the task, can send it,
   edit it or refuse it, also from the phone; an agent waiting for approval counts as needing the user (notification).
   A team may turn on "Automatic" (`claude_auto`), and the sheet warns that this is the gray area above. Handoffs
   to agy go through directly: that is the use agy's terms describe.
5. `tofu team` is authenticated by a per-start random key (`TOFU_TEAM_KEY`, 32 bytes) in the agent's environment. The
   daemon keeps only its SHA-256 and compares in constant time. The routes are `/internal/team*`, loopback only,
   like the hooks. A key gives an agent nothing outside its own session, and only the orchestrator can hand out
   tasks.
6. Handoffs live in the daemon's memory (at most 200). After a restart, the agents and the team are still there, but
   the list of handed-out tasks is lost. The orchestrator's transcript still has them.
7. Every agent can start with `--model` and `--effort` (Claude: `low…max`; agy: `none…max`) and, for agy,
   `--mode`. They are kept on the agent and used again on resume. The model list comes from the device:
   Claude's aliases, and `agy models` for agy (cached for an hour). Each agent's tab shows what its statusline says
   it runs on, so a fallback is visible.
8. Tofu's rule changes from "never run an agent loop" to: Tofu never drives an agent by itself. It types into
   agents only what a person, or the orchestrator a person set up, wrote, through the agents' own interactive
   input. Still forbidden: `claude -p` / Agent SDK / `agy -p`, credentials, model APIs, injected prompts or tools,
   and using an agent as a model proxy.

## Consequences
- AGENTS.md rule 1 and DESIGN §20 rule 3 are reworded to match.
- An orchestra can use the 5-hour window fast. Each agent keeps its budget (§18), and the orchestrator can read the
  usage with `tofu usage`.
- The worker agents run in the session's folder unless the orchestrator's tasks say otherwise. Worktree per role is
  left for later.
- If Anthropic or Google change their terms, re-read them (§20 rule 5). Turning off `claude_auto` stays the safe
  default.
