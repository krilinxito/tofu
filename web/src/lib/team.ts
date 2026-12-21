// Orchestra mode (DESIGN §9.7): an org chart of roles, and the first
// message the orchestrator gets. Tofu shows that message before sending it.
import { kindLabel } from './sessions'
import type { Member, Team } from './types'

export const ORCHESTRATOR = 'orchestrator'

export interface Template {
  id: string
  name: string
  hint: string
  members: Member[]
}

export const templates: Template[] = [
  {
    id: 'claude-leads',
    name: 'Claude leads, Neon builds',
    hint: 'Opus plans and checks; Gemini Neon agents write the code.',
    members: [
      { role: ORCHESTRATOR, kind: 'claude', model: 'opus', effort: 'high' },
      { role: 'worker', kind: 'agy', model: 'gemini-4-neon-medium', mode: 'accept-edits', max: 2, note: 'Writes and runs the code' },
    ],
  },
  {
    id: 'design',
    name: 'Architect, designer and workers',
    hint: 'Opus leads, another Opus owns the look, Neon builds.',
    members: [
      { role: ORCHESTRATOR, kind: 'claude', model: 'opus', effort: 'high' },
      { role: 'designer', kind: 'claude', model: 'opus', effort: 'high', note: 'Visual design, UI and UX decisions, reviews screens' },
      { role: 'worker', kind: 'agy', model: 'gemini-4-neon-medium', mode: 'accept-edits', max: 3, note: 'Writes and runs the code' },
    ],
  },
  {
    id: 'neon-leads',
    name: 'Neon leads, Opus reviews',
    hint: 'Gemini Neon plans and builds; Opus reviews before it is done.',
    members: [
      { role: ORCHESTRATOR, kind: 'agy', model: 'gemini-4-neon-high' },
      { role: 'reviewer', kind: 'claude', model: 'opus', effort: 'high', note: 'Reviews changes for bugs and design' },
      { role: 'worker', kind: 'agy', model: 'gemini-4-neon-medium', mode: 'accept-edits', max: 2, note: 'Writes and runs the code' },
    ],
  },
]

/** A copy of a template's members, safe to edit. */
export function fromTemplate(t: Template): Member[] {
  return t.members.map((m) => ({ ...m }))
}

/** A role name the daemon takes: lowercase letters, digits and -. */
export function roleSlug(s: string): string {
  return s
    .toLowerCase()
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 24)
}

export const MAX_DEPTH = 4 // levels of leads under the orchestrator
export const MAX_MEMBERS = 16
export const MAX_PER_ROLE = 6
export const MAX_CONTEXT = 6000

/** Picks a unique slug like "role-2" or "worker-2". */
export function nextRoleName(members: Member[], base = 'role'): string {
  const clean = roleSlug(base) || 'role'
  const used = new Set(members.map((m) => m.role))
  if (!used.has(clean) && clean !== ORCHESTRATOR) return clean
  let n = 2
  while (used.has(`${clean}-${n}`)) n++
  return `${clean}-${n}`.slice(0, 24)
}

/** Clones a role with its model, instructions and lead, placed beside it. */
export function duplicateRole(members: Member[], role: string): { members: Member[]; created: string } | null {
  if (members.length >= MAX_MEMBERS) return null
  const src = members.find((m) => m.role === role)
  if (!src || src.role === ORCHESTRATOR) return null
  const created = nextRoleName(members, src.role.replace(/-\d+$/, ''))
  const copy: Member = {
    ...src,
    role: created,
    x: (src.x ?? 12) + NODE_W + 20,
    y: src.y ?? 116,
  }
  return { members: [...members, copy], created }
}

/** The role that hands this one its tasks ('' for the orchestrator). */
export const leadOf = (m: Member) => (m.role === ORCHESTRATOR ? '' : m.reports_to || ORCHESTRATOR)

/** The roles whose lead is role, in the chart's order. */
export const reportsOf = (members: Member[], role: string) => members.filter((m) => leadOf(m) === role)

/** How many steps a role is under the orchestrator; Infinity in a loop or
 *  under a role that isn't there. */
export function depthOf(members: Member[], role: string): number {
  let cur = members.find((m) => m.role === role)
  let n = 0
  while (cur && cur.role !== ORCHESTRATOR) {
    if (++n > members.length) return Infinity
    const lead = leadOf(cur)
    cur = members.find((m) => m.role === lead)
  }
  return cur ? n : Infinity
}

/** The chart top-down, each role after its lead, with its depth. Roles
 *  that hang from nothing come last, at depth 1. */
export function inOrder(members: Member[]): { m: Member; depth: number }[] {
  const out: { m: Member; depth: number }[] = []
  const seen = new Set<string>()
  const walk = (role: string, depth: number) => {
    for (const m of reportsOf(members, role)) {
      if (seen.has(m.role)) continue
      seen.add(m.role)
      out.push({ m, depth })
      walk(m.role, depth + 1)
    }
  }
  const top = members.find((m) => m.role === ORCHESTRATOR)
  if (top) {
    seen.add(top.role)
    out.push({ m: top, depth: 0 })
    walk(top.role, 1)
  }
  for (const m of members) if (!seen.has(m.role)) out.push({ m, depth: 1 })
  return out
}

/** Whether report may report to lead: no loop, not too deep. */
export function canReport(members: Member[], lead: string, report: string): boolean {
  if (report === ORCHESTRATOR || lead === report) return false
  const trial = members.map((m) => (m.role === report ? { ...m, reports_to: lead === ORCHESTRATOR ? '' : lead } : m))
  return trial.every((m) => depthOf(trial, m.role) <= MAX_DEPTH)
}

/** The chart with a role gone; its reports move up to its lead. */
export function withoutRole(members: Member[], role: string): Member[] {
  const gone = members.find((m) => m.role === role)
  if (!gone || role === ORCHESTRATOR) return members
  const up = gone.reports_to ?? ''
  return members.filter((m) => m !== gone).map((m) => (m.reports_to === role ? { ...m, reports_to: up } : m))
}

/** The chart with a role renamed, its reports following it. */
export function renamed(members: Member[], from: string, to: string): Member[] {
  return members.map((m) => ({
    ...m,
    role: m.role === from ? to : m.role,
    reports_to: m.reports_to === from ? to : m.reports_to,
  }))
}

/** What is wrong with an org chart, or '' when it can start. */
export function teamProblem(members: Member[]): string {
  const roles = members.map((m) => m.role)
  if (roles.filter((r) => r === ORCHESTRATOR).length !== 1) return 'A team needs one orchestrator.'
  if (members.length < 2) return 'Add at least one role under the orchestrator.'
  if (members.length > MAX_MEMBERS) return `Up to ${MAX_MEMBERS - 1} roles under the orchestrator.`
  for (const r of roles) {
    if (!/^[a-z0-9][a-z0-9-]{0,23}$/.test(r)) return `“${r || '(empty)'}” is not a role name: letters, digits and -.`
    if (roles.indexOf(r) !== roles.lastIndexOf(r)) return `The role “${r}” is there twice.`
  }
  for (const m of members) {
    if (m.role === ORCHESTRATOR && m.reports_to) return 'The orchestrator reports to nobody.'
    if (m.reports_to && m.reports_to !== ORCHESTRATOR && !roles.includes(m.reports_to))
      return `${m.role} reports to “${m.reports_to}”, which isn't in the team.`
    if (depthOf(members, m.role) > MAX_DEPTH) return `${m.role} is in a loop or more than ${MAX_DEPTH} levels down.`
    if ((m.context ?? '').length > MAX_CONTEXT) return `The instructions for ${m.role} are too long.`
  }
  return ''
}

const describe = (m: Member) =>
  [kindLabel[m.kind] ?? m.kind, m.model, m.effort ? `effort ${m.effort}` : ''].filter(Boolean).join(', ')

const sentence = (s: string) => s.trim().replace(/\.?$/, '.')

/** The lines naming a lead's reports and how to reach them. */
function teamLines(team: Team, lead: string, hasGit = true): string[] {
  const mine = reportsOf(team.members, lead)
  const askFlags = hasGit
    ? '(flags: --fresh to clear an idle worker first, --worktree <name>, --file <path>)'
    : '(flags: --fresh to clear an idle worker first, --file <path>)'
  const lines = [
    'Your team. Keep each task short and specific: name the exact files to read/edit, the goal, and the test or check to run. Avoid pasting large blocks of code or history—for multi-part work, write a short shared plan file in the repo and point workers to it.',
    ...mine.map((m) => {
      const under = reportsOf(team.members, m.role).map((r) => r.role)
      const extras = [
        (m.max ?? 1) > 1 ? `up to ${m.max} at once` : '',
        m.owns?.trim() ? `owns ${m.owns.trim()}` : '',
        hasGit && m.worktree ? 'own git worktree' : '',
        m.fresh ? 'fresh context per task' : '',
      ].filter(Boolean)
      return (
        `- ${m.role}: ${describe(m)}${extras.length ? `, ${extras.join(', ')}` : ''}.` +
        (m.note ? ` ${sentence(m.note)}` : '') +
        (under.length ? ` It leads ${under.join(', ')}: hand it a whole part and it splits it up.` : '')
      )
    }),
    '',
    'Run these in your shell:',
    `- tofu team ask <role> "<task>"            hand out a task; prints its id ${askFlags}`,
    '- tofu team wait <id> [<id>...] [--any]    wait for all (or --any) to finish; prints files changed and answer (--full for untruncated)',
    '- tofu team                                the team, shared board notes, context %, tokens, and files changed per task',
    '- tofu team note "<contract or path>"      pin a short shared note on the team board so every role sees it',
    hasGit
      ? '- tofu team diff [id|agent|wt] [path]      review the git diff of a worktree or checkout'
      : '- tofu team diff [id] [path]               see disk snapshot changes (no git in this folder)',
    ...(hasGit ? ['- tofu team merge <id|agent|wt> [--remove] merge a worker’s committed worktree branch into main'] : []),
    '- tofu team clear <agent>                  clear an idle agent’s context before an unrelated task',
    '- tofu team cancel <id>                    cancel an open handoff (e.g. pending approval or stuck)',
    '- tofu team stop <agent>                   stop an agent you no longer need',
    '',
    mine.length > 1 || mine.some((m) => (m.max ?? 1) > 1)
      ? 'Hand out independent tasks together, then wait with `tofu team wait <id1> <id2> ...` (or `--any`). Use `--fresh` or `clear` before giving an idle worker an unrelated task or when its context gets full. Verify changes before calling it done.'
      : 'Use `--fresh` or `clear` before giving an idle worker an unrelated task or when its context gets full. Verify changes before calling it done.',
  ]
  if (!hasGit) {
    lines.push(
      'This project is not a git repository (no worktrees). Assign distinct folders or files to parallel workers so they do not overwrite each other.',
    )
  } else if (mine.some((m) => !m.worktree) && (mine.length > 1 || mine.some((m) => (m.max ?? 1) > 1))) {
    lines.push('For parallel workers sharing the main folder, assign non-overlapping files/folders (or pass `--worktree <name>`).')
  }
  if (mine.some((m) => m.kind === 'claude') && !team.claude_auto) lines.push('Tasks for Claude agents wait until I approve them.')
  return lines
}

function ownLines(m: Member): string[] {
  const lines: string[] = []
  if (m.context?.trim()) lines.push('', 'My instructions for you:', m.context.trim())
  lines.push(
    '',
    m.subagents
      ? 'You may start subagents of your own for parts of your work.'
      : "Don't start subagents of your own: do the work yourself" + (m.role === ORCHESTRATOR ? ' or hand it to your team.' : '.'),
  )
  return lines
}

/**
 * The orchestrator's first message: the user's goal (optional), then who is
 * in the team and how to reach them. It is a message from the user, shown
 * and editable before it is sent; Tofu adds nothing behind it.
 */
export function brief(goal: string, team: Team, hasGit = true): string {
  const top = team.members.find((m) => m.role === ORCHESTRATOR) ?? { role: ORCHESTRATOR, kind: '' }
  const g = goal.trim()
  const lines = g ? [g, '', '---'] : []
  lines.push(
    g
      ? 'You are the orchestrator of a team in Tofu. Keep going until the goal above is done; stop to ask me only if you are truly blocked.'
      : 'You are the orchestrator of a team in Tofu. I haven’t told you the goal yet: start by asking me what it is.',
  )
  if (team.plan_first) {
    lines.push(
      '',
      'Plan with me first. Before you hand out any work, ask me questions (with your question tool when you have one, one question at a time) until we agree on the architecture: what to build, its parts, and which role does which. Then write the plan down in one message and wait for my OK. Only after that, hand out tasks.',
    )
  }
  lines.push(...ownLines(top), '', ...teamLines(team, ORCHESTRATOR, hasGit))
  return lines.join('\n')
}

/** What a new agent of a role is told before its first task (ADR 0025). */
export function roleBrief(team: Team, m: Member, hasGit = true): string {
  const lead = leadOf(m)
  const lines = [
    `You are the ${m.role} in a team in Tofu. Your lead, the ${lead}, hands you tasks. Do each one, then end your turn with a brief structured answer: files changed, test/check results, and any blockers. Avoid long recaps. Run \`tofu team\` (read-only) to see shared board notes and what other roles changed, and use \`tofu team note "<contract or asset path>"\` to share interfaces, dimensions, or asset paths other roles need.`,
  ]
  if (m.owns?.trim()) {
    lines.push('', `Your assigned paths: ${m.owns.trim()}. Stay inside these paths unless your lead asks otherwise.`)
  }
  if (hasGit && m.worktree) {
    lines.push('', 'You run in your own git worktree and branch so parallel work does not collide. Commit your changes on your branch (leaving the working tree clean) before ending your turn so your lead can diff and merge cleanly.')
  }
  if (m.note?.trim()) lines.push('', `Your role: ${sentence(m.note)}`)
  lines.push(...ownLines(m))
  if (reportsOf(team.members, m.role).length) {
    lines.push('', 'You lead part of the team. Split your tasks into parts for them.', ...teamLines(team, m.role, hasGit))
  }
  lines.push('', '---', 'Your first task:')
  return lines.join('\n')
}

/** The team as it is sent: every role but the orchestrator gets its brief. */
export function withBriefs(team: Team, hasGit = true): Team {
  return { ...team, members: team.members.map((m) => (m.role === ORCHESTRATOR ? { ...m, brief: undefined } : { ...m, brief: roleBrief(team, m, hasGit) })) }
}

/** A team as a blueprint keeps it: the architecture, no policy or briefs. */
export function architecture(team: Team): Team {
  return {
    members: team.members.map(({ brief: _b, ...m }) => m),
    plan_first: team.plan_first || undefined,
  }
}

export const NODE_W = 176
export const NODE_H = 64
const GAP_X = 20
const ROW_H = 104
const PAD = 12

/** Places the chart as a tree: each lead centred over its reports. */
export function tidy(members: Member[]): Member[] {
  const pos = new Map<string, { x: number; y: number }>()
  let next = PAD
  const place = (m: Member, depth: number): number => {
    const kids = reportsOf(members, m.role).filter((k) => !pos.has(k.role))
    pos.set(m.role, { x: 0, y: PAD + depth * ROW_H })
    let x: number
    if (!kids.length) {
      x = next
      next += NODE_W + GAP_X
    } else {
      const xs = kids.map((k) => place(k, depth + 1))
      x = (xs[0] + xs[xs.length - 1]) / 2
    }
    pos.get(m.role)!.x = x
    return x
  }
  const top = members.find((m) => m.role === ORCHESTRATOR)
  if (top) place(top, 0)
  for (const m of members) if (!pos.has(m.role)) place(m, 1)
  return members.map((m) => ({ ...m, ...pos.get(m.role) }))
}

/** Whether a chart has places of its own (a blueprint the user arranged). */
export const placed = (members: Member[]) => members.some((m) => m.x || m.y)
