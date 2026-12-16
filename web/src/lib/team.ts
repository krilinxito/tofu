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
      { role: 'worker', kind: 'agy', model: 'gemini-4-neon-high', mode: 'accept-edits', max: 2, note: 'Writes and runs the code' },
    ],
  },
  {
    id: 'design',
    name: 'Architect, designer and workers',
    hint: 'Opus leads, another Opus owns the look, Neon builds.',
    members: [
      { role: ORCHESTRATOR, kind: 'claude', model: 'opus', effort: 'high' },
      { role: 'designer', kind: 'claude', model: 'opus', effort: 'high', note: 'Visual design, UI and UX decisions, reviews screens' },
      { role: 'worker', kind: 'agy', model: 'gemini-4-neon-high', mode: 'accept-edits', max: 3, note: 'Writes and runs the code' },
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

/** What is wrong with an org chart, or '' when it can start. */
export function teamProblem(members: Member[]): string {
  const roles = members.map((m) => m.role)
  if (roles.filter((r) => r === ORCHESTRATOR).length !== 1) return 'A team needs one orchestrator.'
  if (members.length < 2) return 'Add at least one role under the orchestrator.'
  if (members.length > 8) return 'Up to 7 roles under the orchestrator.'
  for (const r of roles) {
    if (!/^[a-z0-9][a-z0-9-]{0,23}$/.test(r)) return `“${r || '(empty)'}” is not a role name: letters, digits and -.`
    if (roles.indexOf(r) !== roles.lastIndexOf(r)) return `The role “${r}” is there twice.`
  }
  return ''
}

const describe = (m: Member) =>
  [kindLabel[m.kind] ?? m.kind, m.model, m.effort ? `effort ${m.effort}` : ''].filter(Boolean).join(', ')

/**
 * The orchestrator's first message: the user's goal, then who is in the
 * team and how to reach them. It is a message from the user, shown and
 * editable before it is sent; Tofu adds nothing behind it.
 */
export function brief(goal: string, team: Team): string {
  const others = team.members.filter((m) => m.role !== ORCHESTRATOR)
  const lines = [
    goal.trim(),
    '',
    '---',
    'You are the orchestrator of a team in Tofu. Keep going until the goal above is done; stop to ask me only if you are truly blocked.',
    '',
    'Your team. Hand each role complete, self-contained tasks: they only see what you write.',
    ...others.map(
      (m) =>
        `- ${m.role}: ${describe(m)}${(m.max ?? 1) > 1 ? `, up to ${m.max} at once` : ''}.${m.note ? ` ${m.note.trim().replace(/\.?$/, '.')}` : ''}`,
    ),
    '',
    'Run these in your shell:',
    '- tofu team ask <role> "<task>"   hand out a task; prints its id',
    '- tofu team wait <id>             wait for its answer; run it again while it says still working',
    '- tofu team                       the team and its tasks',
    '- tofu team stop <agent>          stop an agent you no longer need',
    '',
    'Roles can work at the same time: hand out several tasks, then wait for each. Check their work before you call the goal done.',
  ]
  if (others.some((m) => m.kind === 'claude') && !team.claude_auto) {
    lines.push('Tasks for Claude agents wait until I approve them.')
  }
  return lines.join('\n')
}
