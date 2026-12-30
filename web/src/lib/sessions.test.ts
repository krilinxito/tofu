import { describe, expect, it } from 'vitest'
import { agentStateText, ago, groupByProject, isWaiting, sessionStatus, sessionTitle, sessionWaitingLabel, sessionWaits, sortSessions, summarizeAgents, type DeviceSession, since, waitingLabel, waitsFor } from './sessions'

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

describe('waiting on a team or command', () => {
  const agent = (state: string, waiting?: string[], waiting_cmd?: string) =>
    ({ id: state, kind: 'claude', state, waiting, waiting_cmd }) as unknown as DeviceSession['agents'][0]
  it('shows a working agent in tofu team wait or running a command as waiting', () => {
    expect(waitsFor(agent('working', ['frontend']))).toEqual(['frontend'])
    expect(agentStateText(agent('working', ['frontend', 'reviewer']))).toBe('Waiting for Frontend, Reviewer')
    expect(agentStateText(agent('working', undefined, 'go test'))).toBe('Waiting: go test')
    expect(waitingLabel(agent('working', undefined, 'command'))).toBe('Waiting for command')
    expect(isWaiting(agent('working', undefined, 'go test'))).toBe(true)
    expect(agentStateText(agent('working'))).toBe('Working')
    // Only while it works: a stale flag on an idle agent means nothing.
    expect(waitsFor(agent('idle', ['frontend']))).toEqual([])
    expect(isWaiting(agent('idle', undefined, 'go test'))).toBe(false)
  })
  it('says a session waits only when every working agent waits', () => {
    const s = (agents: DeviceSession['agents']) => ({ agents }) as DeviceSession
    expect(sessionWaits(s([agent('working', ['x']), agent('idle')]))).toBe(true)
    expect(sessionWaitingLabel(s([agent('working', ['x']), agent('idle')]))).toBe('Waiting for its team')
    expect(sessionWaits(s([agent('working', undefined, 'go test')]))).toBe(true)
    expect(sessionWaitingLabel(s([agent('working', undefined, 'go test')]))).toBe('Waiting for command')
    expect(sessionWaits(s([agent('working', ['x']), agent('working')]))).toBe(false)
    expect(sessionWaits(s([agent('idle')]))).toBe(false)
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
