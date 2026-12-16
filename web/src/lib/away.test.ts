import { describe, expect, it } from 'vitest'
import { dueEnds, isPending, loadPending, savePending, type PendingEnd } from './away'
import { silent, SILENT_MS } from './events'
import type { DeviceSession } from './sessions'

const mem = () => {
  const m = new Map<string, string>()
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) }
}

describe('ending a session once its computer is back', () => {
  const now = 1_800_000_000_000
  it('keeps the wishes on this client, a week at most', () => {
    const st = mem()
    const xs: PendingEnd[] = [
      { device: 'pc', id: 's1', at: now - 1000 },
      { device: 'pc', id: 'old', at: now - 8 * 24 * 3600_000 },
    ]
    savePending(xs, st)
    expect(loadPending(st, now)).toEqual([xs[0]])
    expect(isPending(xs, 'pc', 's1')).toBe(true)
    expect(isPending(xs, 'laptop', 's1')).toBe(false)
    st.setItem('tofu.endWhenBack', 'not json')
    expect(loadPending(st, now)).toEqual([])
  })
  it('ends the live ones and forgets the rest when the computer answers', () => {
    const xs: PendingEnd[] = ['live', 'ended', 'gone'].map((id) => ({ device: 'pc', id, at: now }))
    xs.push({ device: 'laptop', id: 'other', at: now })
    const sessions = [{ id: 'live' }, { id: 'ended', ended_at: 5 }] as DeviceSession[]
    expect(dueEnds(xs, 'pc', sessions)).toEqual({ end: ['live'], drop: ['ended', 'gone'] })
  })
})

describe('a silent event stream', () => {
  it('counts as lost only once its device has shown it pings', () => {
    expect(silent(0, SILENT_MS + 1, true)).toBe(true)
    expect(silent(0, SILENT_MS - 1, true)).toBe(false)
    expect(silent(0, SILENT_MS * 10, false)).toBe(false) // an older daemon, quiet
  })
})
