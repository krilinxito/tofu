import { describe, expect, it } from 'vitest'
import { blueprintRunnable, collectCliIssues, installedCodingAgents, proposalRoleRows, proposalTitle } from './composer'
import type { Blueprint, CLIStatus, TeamRequest } from './types'

describe('composer & onboarding helpers', () => {
  it('filters shell out of installed coding agents', () => {
    expect(installedCodingAgents(['claude', 'shell'])).toEqual(['claude'])
    expect(installedCodingAgents(['shell'])).toEqual([])
    expect(installedCodingAgents(null)).toEqual([])
  })

  it('checks whether a saved blueprint can run on installed CLIs', () => {
    const bp: Blueprint = {
      id: 'b1',
      name: 'Claude + Agy',
      source: 'device',
      team: {
        members: [
          { role: 'orchestrator', kind: 'claude' },
          { role: 'builder', kind: 'agy' },
        ],
      },
    }
    expect(blueprintRunnable(bp, ['claude', 'shell'])).toBe(false)
    expect(blueprintRunnable(bp, ['claude', 'agy', 'shell'])).toBe(true)

    const remoteBp: Blueprint = {
      ...bp,
      team: {
        members: [
          { role: 'orchestrator', kind: 'claude' },
          { role: 'builder', kind: 'agy', device: 'gpu-box' },
        ],
      },
    }
    expect(blueprintRunnable(remoteBp, ['claude', 'shell'], 'laptop')).toBe(true)
  })

  it('derives quiet CLI onboarding issues only when unconnected or outdated', () => {
    const healthy: CLIStatus[] = [
      { agent: 'claude', installed: true, hooks_supported: true, hooks_connected: true, mcp_connected: true, version: '2.1.348' },
      { agent: 'agy', installed: false, hooks_supported: true, hooks_connected: false, mcp_connected: false },
    ]
    expect(collectCliIssues(healthy)).toEqual([])

    const needsConnect: CLIStatus[] = [
      {
        agent: 'claude',
        installed: true,
        hooks_supported: true,
        hooks_connected: false,
        mcp_connected: false,
        outdated_warning: 'Claude Code 1.0.95 is outdated.',
        update_hint: 'claude update',
      },
    ]
    const issues = collectCliIssues(needsConnect)
    expect(issues).toHaveLength(2)
    expect(issues[0]).toMatchObject({ kind: 'connect', actionLabel: 'Connect Claude Code' })
    expect(issues[1]).toMatchObject({ kind: 'outdated', updateHint: 'claude update' })
  })

  it('formats TeamRequest proposals cleanly for in-chat cards', () => {
    const req: TeamRequest = {
      id: 'r1',
      session: 's1',
      agent: 'a1',
      blueprint: 'Custom team',
      reason: 'Split UI and API cleanly',
      state: 'pending',
      at: 1700000000,
      team: {
        members: [
          { role: 'orchestrator', kind: 'claude' },
          {
            role: 'frontend',
            kind: 'claude',
            model: 'sonnet',
            skills: ['unslop-ui'],
            owns: 'web/',
            worktree: true,
            context: '- Minimalist Hobonichi UI\n- No pill soup',
          },
          {
            role: 'backend',
            kind: 'claude',
            model: 'opus',
            effort: 'high',
            note: 'Strict Go tests',
          },
        ],
      },
    }
    expect(proposalTitle(req)).toBe('Proposed team')
    expect(proposalTitle({ ...req, blueprint: 'Web Squad' })).toBe('Proposed team: Web Squad')

    const rows = proposalRoleRows(req)
    expect(rows).toHaveLength(2)
    expect(rows[0]).toMatchObject({
      role: 'frontend',
      kindName: 'Claude Code',
      spec: 'sonnet',
      skills: ['unslop-ui'],
      owns: 'web/',
      worktree: true,
      focus: 'Minimalist Hobonichi UI',
    })
    expect(rows[1]).toMatchObject({
      role: 'backend',
      spec: 'opus high',
      focus: 'Strict Go tests',
    })
  })
})
