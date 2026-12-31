import { describe, expect, it } from 'vitest'
import { Notices, oldNews } from './notices'
import type { DeviceSession } from './sessions'
import type { Agent, AgentState } from './types'

const PC = { url: 'http://pc', name: 'pc' }
const LAPTOP = { url: 'http://laptop', name: 'laptop' }
const T = 1_000_000 // seconds

const agent = (state: AgentState, at: number, more: Partial<Agent> = {}) => ({ id: 'a1', kind: 'claude', state, attention: false, updated_at: T + at, ...more }) as Agent
const session = (agents: Agent[], more: Partial<DeviceSession> = {}) => ({ id: 's1', device: PC.url, title: 'Fix login', project: 'web', agents, updated_at: T, ...more }) as DeviceSession

/** Runs steps of [seconds, sessions, watching?] and lists what was said. */
function run(steps: [number, DeviceSession[], boolean?][], devices = [PC]) {
  const n = new Notices()
  n.look([], devices, (T - 100) * 1000, false)
  return steps.map(([at, xs, watching]) => {
    const r = n.look(xs, devices, (T + at) * 1000, !!watching)
    return [...r.show.map((x) => `${x.title} | ${x.body}`), ...r.clear.map((x) => `clear ${x}`)].join()
  })
}

describe('notices', () => {
  it('tells once that an agent needs the user, and takes it back', () => {
    const ask = [session([agent('needs_input', 0)])]
    expect(run([[0, ask], [2, ask], [3, ask], [60, ask], [61, [session([agent('working', 61)])]]])).toEqual(['', '', 'Claude Code needs you | Fix login · web', '', 'clear s1'])
  })
  it('tells once about a task to approve, whatever the agent does next', () => {
    const h = (id: string) => ({ id, state: 'approval', from: 'a1' })
    const ask = (state: AgentState, at: number, ...ids: string[]) =>
      [session([agent(state, at, { approvals: ids.length })], { handoffs: ids.map(h) as DeviceSession['handoffs'] })]
    const said = 'Claude Code needs you | Fix login · web'
    const steps: [number, DeviceSession[]][] = [
      [0, ask('working', 0, 'h1')], [4, ask('working', 0, 'h1')],
      [9, ask('idle', 9, 'h1')], [20, ask('idle', 9, 'h1')],
      [30, ask('idle', 9, 'h1', 'h2')], [34, ask('idle', 9, 'h1', 'h2')],
      [40, ask('idle', 9, 'h2')], [50, ask('idle', 9, 'h2')],
      [60, [session([agent('idle', 9)])]],
    ]
    expect(run(steps)).toEqual(['', said, '', '', '', said, '', '', 'clear s1'])
  })
  it('knows which notifications of a browser are old news', () => {
    const n = (session: string) => ({ data: { session } })
    const live = [session([agent('needs_input', 0)]), session([agent('working', 0)], { id: 's2' }), session([agent('idle', 0, { approvals: 1 })], { id: 's3' })]
    expect(oldNews([n('s1'), n('s2'), n('s3'), n('elsewhere'), {}], live)).toEqual([n('s2')])
  })
  it('tells about budgets: past the warning, and stopped', () => {
    const warned = [session([agent('working', 0, { alert: 'warn' })])]
    const stopped = [session([agent('over_limit', 9)])]
    expect(run([[0, warned], [4, warned], [9, stopped], [13, stopped], [20, [session([agent('working', 20)])]]])).toEqual([
      '',
      'Claude Code is past its budget warning | Fix login · web',
      '',
      'Claude Code reached a limit | Fix login · web',
      'clear s1',
    ])
  })
  it('says nothing about what resolves itself', () => {
    expect(run([[0, [session([agent('needs_input', 0)])]], [2, [session([agent('working', 2)])]], [9, [session([agent('working', 2)])]]])).toEqual(['', '', ''])
  })
  it('says nothing to a user who is looking, then or later', () => {
    const ask = [session([agent('needs_input', 0)])]
    expect(run([[0, ask, true], [5, ask, true], [20, ask]])).toEqual(['', '', ''])
    expect(run([[0, ask], [4, ask], [5, ask, true]])).toEqual(['', 'Claude Code needs you | Fix login · web', 'clear s1'])
  })
  it('tells when a long turn ends, not a short one', () => {
    const done = (at: number) => [session([agent('idle', at, { attention: true })])]
    expect(run([[0, [session([agent('working', 0)])]], [40, done(40)], [43, done(40)]])[2]).toBe('Claude Code finished | Fix login · web')
    expect(run([[0, [session([agent('working', 0)])]], [10, done(10)], [13, done(10)], [90, done(10)]])).toEqual(['', '', '', ''])
  })
  it('says nothing about what was waiting before the app opened', () => {
    const n = new Notices()
    const ask = [session([agent('needs_input', -500)])]
    for (const at of [0, 5, 50]) expect(n.look(ask, [PC], (T + at) * 1000, false)).toEqual({ show: [], clear: [] })
  })
  it('names the device when there are several, and the question before the rest', () => {
    const xs = [session([agent('needs_input', 0), agent('error', 0, { id: 'a2', kind: 'agy' })], { device: LAPTOP.url, title: '' })]
    const out = run([[0, xs], [3, xs]], [PC, LAPTOP])[1]
    expect(out).toContain('laptop')
    expect(out.split('|').length).toBe(2) // one notice per session
  })
  it('clears the notice of a session that ended', () => {
    const ask = [session([agent('needs_input', 0)])]
    expect(run([[0, ask], [3, ask], [9, []]])[2]).toBe('clear s1')
  })
})
