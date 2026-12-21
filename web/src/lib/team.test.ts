import { describe, expect, it } from 'vitest'
import type { Member } from './types'
import {
  architecture,
  brief,
  canReport,
  duplicateRole,
  fromTemplate,
  inOrder,
  nextRoleName,
  NODE_W,
  renamed,
  roleBrief,
  roleSlug,
  teamProblem,
  templates,
  tidy,
  withBriefs,
  withoutRole,
} from './team'

const chart = (): Member[] => [
  { role: 'orchestrator', kind: 'claude', context: 'Keep the API small.' },
  { role: 'backend', kind: 'agy', note: 'Owns the server', subagents: true },
  { role: 'db', kind: 'claude', reports_to: 'backend', context: 'Postgres only.' },
  { role: 'frontend', kind: 'agy', max: 2 },
]

describe('team', () => {
  it('starts from templates that can run', () => {
    for (const t of templates) expect(teamProblem(fromTemplate(t))).toBe('')
    const a = fromTemplate(templates[0])
    a[0].model = 'sonnet'
    expect(templates[0].members[0].model).toBe('opus') // a copy
  })

  it('finds what keeps a team from starting', () => {
    const lead = { role: 'orchestrator', kind: 'claude' }
    expect(teamProblem([lead])).toMatch(/at least one/)
    expect(teamProblem([{ role: 'x', kind: 'agy' }, { role: 'y', kind: 'agy' }])).toMatch(/one orchestrator/)
    expect(teamProblem([lead, { role: 'a', kind: 'agy' }, { role: 'a', kind: 'agy' }])).toMatch(/twice/)
    expect(teamProblem([lead, { role: 'Bad Role', kind: 'agy' }])).toMatch(/not a role name/)
    expect(teamProblem([lead, { role: '', kind: 'agy' }])).toMatch(/\(empty\)/)
  })

  it('makes role names the daemon takes', () => {
    expect(roleSlug('Diseñador UI')).toBe('disenador-ui')
    expect(roleSlug('  --Tests!! ')).toBe('tests')
    expect(roleSlug('a'.repeat(40))).toHaveLength(24)
  })

  it('briefs the orchestrator after the goal', () => {
    const team = { members: fromTemplate(templates[1]) }
    const b = brief('  Build the settings page  ', team)
    expect(b.startsWith('Build the settings page\n\n---\n')).toBe(true)
    expect(b).toContain('- designer: Claude Code, opus, effort high. Visual design, UI and UX decisions, reviews screens.')
    expect(b).toContain('- worker: Antigravity, gemini-4-neon-medium, up to 3 at once. Writes and runs the code.')
    expect(b).toContain('tofu team ask <role>')
    expect(b).toContain('tofu team wait <id> [<id>...] [--any]')
    expect(b).toContain('tofu team note "<contract or path>"')
    expect(b).toContain('tofu team diff [id|agent|wt]')
    expect(b).toContain('tofu team merge <id|agent|wt>')
    expect(b).toContain('tofu team clear <agent>')
    expect(b).toContain('tofu team cancel <id>')
    expect(b).toContain('wait until I approve')
    expect(brief('x', { ...team, claude_auto: true })).not.toContain('approve')
    expect(b).not.toContain('orchestrator:')

    // Non-git brief omits merge and instructs parallel workers to use distinct folders.
    const noGit = brief('Build game', team, false)
    expect(noGit).toContain('not a git repository')
    expect(noGit).toContain('distinct folders')
    expect(noGit).not.toContain('tofu team merge')
  })

  it('checks the hierarchy', () => {
    expect(teamProblem(chart())).toBe('')
    const loop = chart()
    loop[1].reports_to = 'db'
    expect(teamProblem(loop)).toMatch(/loop/)
    const lost = chart()
    lost[2].reports_to = 'nobody'
    expect(teamProblem(lost)).toMatch(/isn't in the team/)
    expect(canReport(chart(), 'db', 'backend')).toBe(false) // a loop
    expect(canReport(chart(), 'frontend', 'db')).toBe(true)
    expect(canReport(chart(), 'db', 'orchestrator')).toBe(false)
  })

  it('keeps reports when a role goes or is renamed', () => {
    const c = withoutRole(chart(), 'backend')
    expect(c.find((m) => m.role === 'db')?.reports_to).toBe('')
    const r = renamed(chart(), 'backend', 'server')
    expect(r.find((m) => m.role === 'db')?.reports_to).toBe('server')
    expect(inOrder(chart()).map((x) => `${x.depth}${x.m.role}`)).toEqual(['0orchestrator', '1backend', '2db', '1frontend'])
  })

  it('briefs the orchestrator with only its own reports', () => {
    const team = { members: chart() }
    const b = brief('Ship search', team)
    expect(b).toContain('- backend: Antigravity. Owns the server. It leads db')
    expect(b).not.toContain('- db:')
    expect(b).toContain('My instructions for you:\nKeep the API small.')
    expect(b).toContain("Don't start subagents of your own")
    expect(b).not.toContain('approve') // no Claude agent reports to it
  })

  it('plans first and takes no goal', () => {
    const b = brief('  ', { members: chart(), plan_first: true })
    expect(b.startsWith('You are the orchestrator')).toBe(true)
    expect(b).toContain('start by asking me what it is')
    expect(b).toContain('Plan with me first')
    expect(b).toContain('wait for my OK')
  })

  it('briefs each role', () => {
    const team = { members: chart() }
    const lead = roleBrief(team, team.members[1])
    expect(lead).toContain('You are the backend in a team in Tofu. Your lead, the orchestrator')
    expect(lead).toContain('Your role: Owns the server.')
    expect(lead).toContain('You may start subagents')
    expect(lead).toContain('- db: Claude Code.')
    expect(lead).toContain('Tasks for Claude agents wait until I approve them.')
    expect(lead.endsWith('Your first task:')).toBe(true)
    const db = roleBrief(team, team.members[2])
    expect(db).toContain('Your lead, the backend')
    expect(db).toContain('Postgres only.')
    expect(db).toContain('tofu team')
    expect(db).not.toContain('tofu team ask')
    const wtTeam = { members: [...chart(), { role: 'mobile', kind: 'agy', worktree: true, owns: 'models/, assets/', fresh: true }] }
    expect(brief('Ship', wtTeam)).toContain('own git worktree')
    expect(brief('Ship', wtTeam)).toContain('owns models/, assets/')
    expect(brief('Ship', wtTeam)).toContain('fresh context per task')
    expect(roleBrief(wtTeam, wtTeam.members[4])).toContain('Commit your changes on your branch')
    expect(roleBrief(wtTeam, wtTeam.members[4])).toContain('Your assigned paths: models/, assets/')
    expect(roleBrief(wtTeam, wtTeam.members[4])).toContain('tofu team note')
    const sent = withBriefs(team)
    expect(sent.members[0].brief).toBeUndefined()
    expect(sent.members[2].brief).toBe(db)
    const arch = architecture({
      ...withBriefs(wtTeam),
      claude_auto: true,
      plan_first: true,
      blueprint: 'Old Name',
    })
    expect(arch.members.every((m) => !m.brief)).toBe(true)
    expect(arch.claude_auto).toBeUndefined()
    expect(arch.blueprint).toBeUndefined()
    expect(arch.plan_first).toBe(true)
    expect(arch.members[4]).toMatchObject({ role: 'mobile', worktree: true, owns: 'models/, assets/', fresh: true })
  })

  it('lays the chart out as a tree', () => {
    const t = tidy(chart())
    const at = (r: string) => t.find((m) => m.role === r)!
    expect(at('db').y).toBeGreaterThan(at('backend').y!)
    expect(at('backend').x).toBe(at('db').x) // over its only report
    expect(at('frontend').x).toBeGreaterThanOrEqual(at('db').x! + NODE_W)
    expect(at('orchestrator').x).toBe((at('backend').x! + at('frontend').x!) / 2)
  })

  it('duplicates roles with unique names and preserves lead and instructions', () => {
    const res = duplicateRole(chart(), 'db')
    expect(res?.created).toBe('db-2')
    const dup = res?.members.find((m) => m.role === 'db-2')
    expect(dup?.reports_to).toBe('backend')
    expect(dup?.context).toBe('Postgres only.')
    expect(duplicateRole(chart(), 'orchestrator')).toBeNull()
    expect(nextRoleName(chart(), 'backend')).toBe('backend-2')
  })
})
