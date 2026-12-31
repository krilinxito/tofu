import { describe, expect, it } from 'vitest'
import type { Daemon } from './api'
import {
  bucketInboxSessions,
  formatWakeTime,
  nextInboxTarget,
  otherInboxCount,
  snoozeUntilPreset,
} from './inboxSidebar'
import type { DeviceSession } from './sessions'
import type { Dev } from './state.svelte'
import type { Agent, DeviceInfo, Session } from './types'

function makeAgent(over: Partial<Agent> = {}): Agent {
  return {
    id: 'a1',
    session: 's1',
    kind: 'claude',
    state: 'idle',
    attention: false,
    mux_session: 'm',
    mux_window: 'w',
    mux_pane: 'p',
    cwd: '/tmp',
    created_at: 100,
    updated_at: 100,
    usage: { tokens: { input: 0, output: 0, cache_read: 0, cache_write: 0 }, share_5h: 0, share_week: 0 },
    budget: { warn_pct: 0, stop_pct: 0, sub_warn_pct: 0 },
    ...over,
  }
}

function makeSession(device: string, over: Partial<Session> = {}): DeviceSession {
  return {
    id: 's1',
    project: 'tofu',
    title: 'Session',
    created_at: 100,
    updated_at: 100,
    state: 'idle',
    agents: [makeAgent()],
    handoffs: [],
    ...over,
    device,
  }
}

function makeDev(url: string, name: string, sessions: DeviceSession[]): Dev {
  return {
    url,
    name,
    api: {} as Daemon,
    online: true,
    error: '',
    info: { name, os: 'windows', version: '0.31.0', tags: null, mux: 'psmux', agents: ['claude'], url } satisfies DeviceInfo,
    sessions,
    projects: null,
    live: true,
    seenAt: 1000,
  }
}

describe('bucketInboxSessions', () => {
  const dev = 'http://127.0.0.1:47800'

  it('buckets live sessions into Pinned, Needs you, Working, Snoozed, and Settled', () => {
    const now = 1000
    const live: DeviceSession[] = [
      makeSession(dev, { id: 's-pin', pinned: true, state: 'working', updated_at: 500 }),
      makeSession(dev, {
        id: 's-ask',
        state: 'needs_input',
        updated_at: 400,
        agents: [makeAgent({ id: 'a-ask', state: 'needs_input', updated_at: 400 })],
      }),
      makeSession(dev, {
        id: 's-attn',
        state: 'idle',
        updated_at: 450,
        agents: [makeAgent({ id: 'a-attn', state: 'idle', attention: true, updated_at: 450 })],
      }),
      makeSession(dev, {
        id: 's-work',
        state: 'working',
        updated_at: 600,
        agents: [makeAgent({ id: 'a-work', state: 'working', updated_at: 600 })],
      }),
      makeSession(dev, { id: 's-snooze-late', snoozed_until: now + 3600, updated_at: 700 }),
      makeSession(dev, { id: 's-snooze-soon', snoozed_until: now + 900, updated_at: 650 }),
      makeSession(dev, { id: 's-settled', settled: true, updated_at: 800 }),
      makeSession(dev, { id: 's-ended', ended_at: 900 }),
    ]

    const b = bucketInboxSessions(live, now)
    expect(b.pinned.map((s) => s.id)).toEqual(['s-pin'])
    expect(b.needsYou.map((s) => s.id)).toEqual(['s-ask', 's-attn'])
    expect(b.working.map((s) => s.id)).toEqual(['s-work'])
    expect(b.idle).toEqual([])
    const rest = (more: object) => makeSession(dev, { id: 's-rest', state: 'idle', updated_at: 1, agents: [makeAgent({ id: 'a-rest', state: 'idle', ...more })] })
    expect(bucketInboxSessions([rest({})], now).idle).toHaveLength(1)
    expect(bucketInboxSessions([rest({ background: ['npm test'] })], now).working).toHaveLength(1)
    expect(bucketInboxSessions([rest({ kind: 'shell', state: 'starting' })], now).idle).toHaveLength(1)
    expect(b.snoozed.map((s) => s.id)).toEqual(['s-snooze-soon', 's-snooze-late'])
    expect(b.settled.map((s) => s.id)).toEqual(['s-settled'])
  })

  it('resurfaces a snoozed session into Needs you once now >= snoozed_until', () => {
    const s = makeSession(dev, { id: 's-wake', snoozed_until: 2000, updated_at: 500 })

    const before = bucketInboxSessions([s], 1999)
    expect(before.snoozed.map((x) => x.id)).toEqual(['s-wake'])
    expect(before.needsYou).toHaveLength(0)

    const after = bucketInboxSessions([s], 2000)
    expect(after.snoozed).toHaveLength(0)
    expect(after.needsYou.map((x) => x.id)).toEqual(['s-wake'])
  })
})

describe('snoozeUntilPreset & formatWakeTime', () => {
  it('computes 15m, 1h, and Tomorrow 09:00 local timestamps', () => {
    const base = new Date(2026, 5, 10, 14, 20, 0).getTime()
    expect(snoozeUntilPreset('15m', base)).toBe(Math.floor((base + 15 * 60_000) / 1000))
    expect(snoozeUntilPreset('1h', base)).toBe(Math.floor((base + 60 * 60_000) / 1000))

    const tom9 = snoozeUntilPreset('tomorrow9', base)
    const dt = new Date(tom9 * 1000)
    expect(dt.getDate()).toBe(11)
    expect(dt.getHours()).toBe(9)
    expect(dt.getMinutes()).toBe(0)
    expect(formatWakeTime(tom9, base)).toMatch(/^Tomorrow /)
  })
})

describe('nextInboxTarget & otherInboxCount', () => {
  it('jumps cleanly across devices, excludes snoozed/settled, and handles Ctrl+Enter excludeCurrent', () => {
    const now = 1000
    const d1 = makeDev('http://pc', 'PC', [
      makeSession('http://pc', {
        id: 's1',
        agents: [makeAgent({ id: 'a1', state: 'needs_input', updated_at: 500 })],
      }),
      makeSession('http://pc', {
        id: 's-snoozed',
        snoozed_until: now + 600,
        agents: [makeAgent({ id: 'a-snz', state: 'needs_input', updated_at: 900 })],
      }),
      makeSession('http://pc', {
        id: 's-settled',
        settled: true,
        agents: [makeAgent({ id: 'a-set', state: 'idle', attention: true, updated_at: 900 })],
      }),
    ])
    const d2 = makeDev('https://mac', 'Mac', [
      makeSession('https://mac', {
        id: 's2',
        agents: [makeAgent({ id: 'a2', state: 'idle', attention: true, updated_at: 400 })],
      }),
    ])

    const devices = [d1, d2]
    expect(otherInboxCount(devices, { device: 'http://pc', session: 's1', agent: 'a1' }, now)).toBe(1)

    // Ctrl+Enter from s1/a1 jumps to Mac s2/a2.
    expect(nextInboxTarget(devices, { device: 'http://pc', session: 's1', agent: 'a1' }, 1, true, now)).toEqual({
      device: 'https://mac',
      session: 's2',
      agent: 'a2',
    })

    // Alt+[ from s1/a1 wraps to Mac s2/a2.
    expect(nextInboxTarget(devices, { device: 'http://pc', session: 's1', agent: 'a1' }, -1, false, now)).toEqual({
      device: 'https://mac',
      session: 's2',
      agent: 'a2',
    })

    // When only current item is left, excludeCurrent returns null.
    expect(nextInboxTarget([d1], { device: 'http://pc', session: 's1', agent: 'a1' }, 1, true, now)).toBeNull()
  })
})
