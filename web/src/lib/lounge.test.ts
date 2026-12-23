import { describe, expect, it } from 'vitest'
import { buildLoungeCats, catStateForAgent, nextRoamSpot } from './lounge'
import type { Agent, Session } from './types'

function mkAgent(p: Partial<Agent> = {}): Agent {
  return {
    id: 'a1',
    session: 's1',
    kind: 'claude',
    state: 'idle',
    attention: false,
    mux_session: 'm',
    mux_window: 'w',
    mux_pane: '%1',
    cwd: '/tmp',
    created_at: 1,
    updated_at: 1,
    usage: { tokens: { input: 0, output: 0, cache_read: 0, cache_write: 0 }, share_5h: 0, share_week: 0 },
    budget: { warn_pct: 25, stop_pct: 65, sub_warn_pct: 15 },
    ...p,
  }
}

describe('CatLounge state mapping', () => {
  it('prioritizes needs_input, approvals, stopped cap, and orchestrator roles', () => {
    expect(catStateForAgent(mkAgent({ state: 'needs_input' }))).toMatchObject({ mood: 'surprised', tone: 'ask', urgent: true })
    expect(catStateForAgent(mkAgent({ state: 'working', approvals: 2 }))).toMatchObject({ mood: 'surprised', bubble: '2 to approve', urgent: true })
    expect(catStateForAgent(mkAgent({ state: 'idle', stopped: true }))).toMatchObject({ mood: 'sleepy', bubble: '5h cap · resting' })
    expect(catStateForAgent(mkAgent({ state: 'working', role: 'orchestrator' }))).toMatchObject({ mood: 'conductor', tone: 'work' })
    expect(catStateForAgent(mkAgent({ state: 'working', role: 'coder', task: 'Fix shaders' }))).toMatchObject({ mood: 'coding', roam: true })
    expect(catStateForAgent(mkAgent({ state: 'idle' }), { night: true })).toMatchObject({ mood: 'night', tone: 'rest' })
  })

  it('places urgent cats first and keeps roam spots inside floor bounds', () => {
    const s: Session = {
      id: 's1',
      project: 'pixel-engine',
      title: 'Shader work',
      created_at: 1,
      updated_at: 1,
      state: 'working',
      agents: [
        mkAgent({ id: 'a-idle', kind: 'agy', role: 'coder', state: 'idle' }),
        mkAgent({ id: 'a-ask', kind: 'claude', role: 'orchestrator', state: 'needs_input' }),
        mkAgent({ id: 'a-ended', kind: 'claude', state: 'ended' }),
      ],
    }
    const cats = buildLoungeCats([{ device: 'http://127.0.0.1:47800', session: s }])
    expect(cats).toHaveLength(2)
    expect(cats[0].agentId).toBe('a-ask')
    expect(cats[0].urgent).toBe(true)
    const pt = nextRoamSpot(cats[0], 3)
    expect(pt.x).toBeGreaterThanOrEqual(14)
    expect(pt.x).toBeLessThanOrEqual(86)
    expect(pt.y).toBeGreaterThanOrEqual(58)
    expect(pt.y).toBeLessThanOrEqual(86)
  })
})
