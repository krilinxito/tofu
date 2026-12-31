import { describe, expect, it } from 'vitest'
import { agentStateText, ago, groupByProject, sessionDoing, sessionStatus, sessionTitle, sessionWaits, sortSessions, summarizeAgents, type DeviceSession, since, waitsFor } from './sessions'

const s = (id: string, updated: number, ended?: number): DeviceSession => ({
  id,
  device: 'https://a',
  project: 'tofu',
  title: '',
  created_at: 0,
  updated_at: updated,
  ended_at: ended,
  state: ended ? 'ended' : 'idle',
  agents: [],
})

describe('sessions', () => {
  it('puts live first, newest first', () => {
    const { live, history } = sortSessions([s('old', 1), s('gone', 5, 9), s('new', 3), s('gone2', 6, 7)])
    expect(live.map((x) => x.id)).toEqual(['new', 'old'])
    expect(history.map((x) => x.id)).toEqual(['gone', 'gone2'])
  })

  it('groups sessions under their projects', () => {
    const at = (x: DeviceSession, project: string, device = 'https://a') => ({ ...x, project, device })
    const busy = at(s('busy', 4), 'web')
    busy.agents = [{ attention: true }] as DeviceSession['agents']
    const xs = [at(s('w1', 2, 8), 'web'), busy, at(s('t1', 3), 'tofu'), at(s('o1', 1), 'tofu', 'https://b')]
    const gs = groupByProject(xs, [
      { device: 'https://a', id: 'web', name: 'Web app' },
      { device: 'https://a', id: 'tofu', name: 'Tofu' },
      { device: 'https://a', id: 'empty', name: 'Alpha' },
      { device: 'https://a', id: 'zed', name: 'Zed' },
    ])
    expect(gs.map((g) => g.name)).toEqual(['Web app', 'Tofu', 'tofu', 'Alpha', 'Zed'])
    expect(gs[0].sessions.map((x) => x.id)).toEqual(['busy', 'w1']) // live first
    expect(gs[0]).toMatchObject({ live: 1, attention: true, last: 8 })
    expect(gs[2]).toMatchObject({ device: 'https://b', project: 'tofu', live: 1, attention: false })
    expect(gs[3]).toMatchObject({ sessions: [], last: 0 })
  })

  it('titles untitled sessions by project and agents', () => {
    const x = s('a', 1)
    expect(sessionTitle(x)).toBe('tofu')
    x.agents = [{ kind: 'claude' }, { kind: 'agy' }, { kind: 'claude' }] as DeviceSession['agents']
    expect(sessionTitle(x)).toBe('tofu · cc + agy')
    x.title = 'Backend'
    expect(sessionTitle(x)).toBe('Backend')
  })

  it('groups repeated agent kinds into counts with busy state', () => {
    const list = [
      { kind: 'claude', state: 'idle' as const },
      { kind: 'agy', state: 'idle' as const },
      { kind: 'claude', state: 'working' as const },
      { kind: 'agy', state: 'idle' as const },
      { kind: 'agy', state: 'working' as const, waiting: ['coder'] },
    ]
    expect(summarizeAgents(list)).toEqual([
      { kind: 'claude', count: 2, busy: true },
      { kind: 'agy', count: 3, busy: false },
    ])
    expect(summarizeAgents(list, true)).toEqual([
      { kind: 'claude', count: 2, busy: false },
      { kind: 'agy', count: 3, busy: false },
    ])
  })

  it('formats ages', () => {
    expect(ago(100, 130)).toBe('now')
    expect(ago(0, 125)).toBe('2m')
    expect(ago(0, 7300)).toBe('2h')
    expect(ago(0, 200000)).toBe('2d')
    expect([since(0, 5), since(0, 125)]).toEqual(['just now', '2m ago'])
  })
})

describe('what an agent is doing', () => {
  const agent = (state: string, more: object = {}) => ({ id: state, kind: 'claude', state, ...more }) as unknown as DeviceSession['agents'][0]
  const ses = (...agents: DeviceSession['agents']) => ({ agents }) as DeviceSession
  it('says it in words', () => {
    expect(waitsFor(agent('working', { waiting: ['frontend'] }))).toEqual(['frontend'])
    expect(agentStateText(agent('working', { waiting: ['frontend', 'reviewer'], waiting_cmd: 'x' }))).toBe('Waiting for Frontend, Reviewer')
    expect(agentStateText(agent('working', { waiting_cmd: 'go test' }))).toBe('Running: go test')
    expect(agentStateText(agent('working', { waiting_cmd: 'command' }))).toBe('Running a command')
    expect(agentStateText(agent('working'))).toBe('Working')
    expect(agentStateText(agent('idle', { background: ['npm test', 'dev server'] }))).toBe('In background: npm test, dev server')
    expect(agentStateText(agent('idle'))).toBe('Idle')
    // A stale flag means nothing.
    expect(waitsFor(agent('idle', { waiting: ['frontend'] }))).toEqual([])
    expect(agentStateText(agent('idle', { waiting_cmd: 'go test' }))).toBe('Idle')
    expect(agentStateText(agent('working', { background: ['npm test'] }))).toBe('Working')
  })
  it('counts a running command as work, and waiting for a team as waiting', () => {
    expect(sessionWaits(ses(agent('working', { waiting: ['x'] }), agent('idle')))).toBe(true)
    expect(sessionWaits(ses(agent('working', { waiting_cmd: 'go test' })))).toBe(false)
    expect(sessionWaits(ses(agent('working', { waiting: ['x'] }), agent('working')))).toBe(false)
    expect(sessionWaits(ses(agent('idle')))).toBe(false)
    expect(sessionDoing(ses(agent('working', { waiting_cmd: 'go test' }), agent('idle')))).toBe('Running: go test')
    expect(sessionDoing(ses(agent('working'), agent('idle', { background: ['x'] })))).toBe('2 agents working')
    expect(sessionDoing(ses(agent('idle')))).toBe('')
    expect(sessionStatus(ses(agent('idle', { background: ['x'], attention: true })))?.text).toBe('In background')
    expect(summarizeAgents([agent('working', { waiting_cmd: 'go test' })])[0].busy).toBe(true)
  })
})

describe('sessionStatus', () => {
  const live = (...agents: { state: string; attention?: boolean; approvals?: number }[]) =>
    sessionStatus({ ...s('a', 1), agents: agents.map((a, i) => ({ id: `${i}`, kind: 'claude', ...a })) } as unknown as DeviceSession)?.text
  it('says what matters most first', () => {
    expect(live({ state: 'working' }, { state: 'needs_input' })).toBe('Needs you')
    expect(live({ state: 'working', approvals: 1 })).toBe('Needs you')
    expect(live({ state: 'working' }, { state: 'error' })).toBe('Error')
    expect(live({ state: 'working' }, { state: 'idle', attention: true })).toBe('Working')
    expect(live({ state: 'idle', attention: true })).toBe('Finished')
    expect(live({ state: 'idle' })).toBeUndefined()
    expect(live()).toBeUndefined()
  })
})
