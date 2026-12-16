# 0025: Team hierarchy, role instructions and blueprints

## Status
Accepted (DESIGN v0.21). Amends ADR 0024.

## Context
ADR 0024 gave a team one level: an orchestrator and roles under it. The user wants to design team architectures once and
reuse them: several levels (a backend lead with its own workers), roles side by side that work in parallel, instructions
per role, a planning phase where the orchestrator asks questions until the architecture is settled, and a say in which
roles may start subagents. They asked that a saved architecture hold only that: the roles, their order and links, and
the instructions. No goal and no project.

## Decision
1. **Hierarchy.** A role may report to another role (`reports_to`; empty means the orchestrator), up to 4 levels under
   the orchestrator, with no loops. A role with reports is a **lead**. Roles under the same lead run at the same time:
   the lead hands out several tasks, then waits for each.
2. **Who delegates.** `tofu team ask` works for any agent with reports, and only towards its **direct reports**. The
   daemon refuses everything else (403, naming the caller's reports). `tofu team stop` works for the orchestrator and
   for an agent's own lead. A handoff records who handed it out (`by`). The rule of ADR 0024 stays: Tofu types into an
   agent only what the user, or a lead the user put in the chart, wrote. Handoffs to Claude agents still wait for the
   user's approval unless the team allows otherwise, whichever lead sends them.
3. **Instructions and the brief.** Each role has optional instructions (`context`, ≤ 6000 characters) and a
   **may use subagents** switch. The client turns them into the role's **brief**: who its lead is, how to answer,
   its instructions, the subagent rule and, for a lead, its reports and the commands. The brief is stored on the
   member (`brief`, ≤ 10000), shown in the editor before starting and in the approval card. The daemon types it
   once, before the first task of each **new** agent of that role, in the same message. An agent already running
   gets only the task. The orchestrator's brief is its first message, as before. Tofu adds nothing else: no system
   prompt and no tool definitions. Subagents are the agent's own feature. Tofu only tells the agent, in the brief,
   whether the user wants it to use them, and shows those it starts (§9.5).
4. **Plan first** (`plan_first`). The orchestrator's brief asks it to settle the architecture with the user before any
   handoff. It asks questions with its own question tool, one at a time, writes the plan down and waits for the user's
   OK. The questions reach the user through Tofu's usual question view (§9.6). The Team panel flags the role that asks
   and opens its tab. This is advice in the brief: Tofu enforces nothing and drives nothing. The goal becomes optional.
   Without one, the orchestrator asks for it.
5. **Blueprints.** A blueprint is `{name, team}`: the members with their links, instructions, positions in the graph,
   and `plan_first`. It holds no goal, no project, no Claude approval policy (chosen at each start) and no briefs
   (built again from the instructions). A device keeps its own blueprints in its database (`blueprints` table;
   `GET/POST /blueprints`, `PUT/DELETE /blueprints/{id}`). A project can hold some in `.tofu/blueprints/<slug>.json`,
   which travel with git (`GET/POST /projects/{p}/blueprints`). That folder is reached through the board's checks: a link
   out of the project is refused (S5), and only `<slug>.json` names are read or written.
6. **Editor.** The org chart is a graph in plain Svelte and SVG, with no new dependency. Cards drag to a place. The dot
   under a card drags onto another card to make that one report to it. **Tidy** lays the chart out as a tree. On a phone
   it is an indented list, with a **Reports to** picker in the role's details. The Team panel draws the same graph live.

## Consequences
- AGENTS.md rule 1 and DESIGN §20 rule 3 say "a lead the user put in the team's chart" next to the orchestrator.
- A deep tree can spend the 5-hour window fast. Budgets per agent (§18) still apply.
- Old teams (one level, no briefs) run as before.
- A blueprint written by another device may name agents or models this device lacks. Choosing it shows the usual
  "This device has no …" problem before starting.
