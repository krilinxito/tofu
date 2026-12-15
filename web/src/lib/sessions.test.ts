import { describe, expect, it } from 'vitest'
import { ago, groupByProject, recentSessions, sessionTitle, sortSessions, type DeviceSession, since } from './sessions'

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

  it('lists the last sessions touched, live or ended', () => {
    const xs = [s('a', 1), s('b', 2, 9), s('c', 3), s('d', 4), s('e', 5), s('f', 6), s('g', 7)]
    expect(recentSessions(xs).map((x) => x.id)).toEqual(['b', 'g', 'f', 'e', 'd'])
    expect(recentSessions(xs, 2).map((x) => x.id)).toEqual(['b', 'g'])
    expect(recentSessions([])).toEqual([])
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

  it('formats ages', () => {
    expect(ago(100, 130)).toBe('now')
    expect(ago(0, 125)).toBe('2m')
    expect(ago(0, 7300)).toBe('2h')
    expect(ago(0, 200000)).toBe('2d')
    expect([since(0, 5), since(0, 125)]).toEqual(['just now', '2m ago'])
  })
})
