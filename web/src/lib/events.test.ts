import { describe, expect, it } from 'vitest'
import { applyEvent } from './events'
import type { DeviceSession } from './sessions'
import type { Session } from './types'

const s = (id: string, state: Session['state'] = 'idle'): Session => ({
  id,
  project: 'p',
  title: '',
  created_at: 1,
  updated_at: 1,
  state,
  agents: [],
})
const d = (x: Session): DeviceSession => ({ ...x, device: 'pc' })

describe('applyEvent', () => {
  it('replaces everything on a snapshot', () => {
    expect(applyEvent([d(s('a'))], { type: 'snapshot', sessions: [s('b')] }, 'pc')).toEqual([d(s('b'))])
    expect(applyEvent([d(s('a'))], { type: 'snapshot' }, 'pc')).toEqual([])
  })
  it('adds, updates and deletes one session', () => {
    let xs = applyEvent([], { type: 'session.created', session: s('a') }, 'pc')
    xs = applyEvent(xs, { type: 'session.created', session: s('b') }, 'pc')
    xs = applyEvent(xs, { type: 'session.updated', session: s('a', 'working') }, 'pc')
    expect(xs.map((x) => [x.id, x.state, x.device])).toEqual([
      ['a', 'working', 'pc'],
      ['b', 'idle', 'pc'],
    ])
    expect(applyEvent(xs, { type: 'session.deleted', id: 'a' }, 'pc').map((x) => x.id)).toEqual(['b'])
  })
  it('ignores events it does not know', () => {
    const xs = [d(s('a'))]
    for (const e of [{ type: 'limit.hit' }, { type: 'session.updated' }]) expect(applyEvent(xs, e, 'pc')).toBe(xs)
  })
})
