import { describe, expect, it } from 'vitest'
import { brief, fromTemplate, roleSlug, teamProblem, templates } from './team'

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
    expect(b).toContain('- worker: Antigravity, gemini-4-neon-high, up to 3 at once. Writes and runs the code.')
    expect(b).toContain('tofu team ask <role>')
    expect(b).toContain('wait until I approve')
    expect(brief('x', { ...team, claude_auto: true })).not.toContain('approve')
    expect(b).not.toContain('orchestrator:')
  })
})
