import { describe, expect, it } from 'vitest'
import { buildLoungeScene, catStateForAgent, catStatus, loungeSummary, loungeCanvasWidth, nextRoamSpot } from './lounge'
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

describe('CatLounge hierarchy, communication edges & multi-session zones', () => {
  it('maps individual agent states cleanly without noisy resting bubbles', () => {
    expect(catStateForAgent(mkAgent({ state: 'needs_input' }))).toMatchObject({ mood: 'surprised', tone: 'ask', urgent: true })
    expect(catStateForAgent(mkAgent({ state: 'working', approvals: 2 }))).toMatchObject({ mood: 'surprised', bubble: '2 to approve', urgent: true })
    expect(catStateForAgent(mkAgent({ state: 'idle', stopped: true }))).toMatchObject({ mood: 'sleepy', bubble: 'Limit reached', tone: 'err' })
    expect(catStateForAgent(mkAgent({ state: 'working', role: 'orchestrator' }))).toMatchObject({ mood: 'conductor', tone: 'work' })
    expect(catStateForAgent(mkAgent({ state: 'working', role: 'coder', task: 'Fix shaders' }))).toMatchObject({ mood: 'coding', roam: true })
    expect(catStateForAgent(mkAgent({ state: 'idle' }))).toMatchObject({ bubble: '', tone: 'rest' })
    expect(catStateForAgent(mkAgent({ state: 'idle' }), { night: true })).toMatchObject({ mood: 'night', bubble: '', tone: 'rest' })
  })

  it('tells who works from who rests', () => {
    expect(catStateForAgent(mkAgent({ state: 'idle', attention: true, background: ['npm test'] }))).toMatchObject({ bubble: 'npm test', tone: 'work' })
    expect(catStateForAgent(mkAgent({ state: 'working', waiting_cmd: 'command' }))).toMatchObject({ bubble: 'Running a command', tone: 'work' })
    // A shell stays "starting": it isn't working.
    expect(catStateForAgent(mkAgent({ kind: 'shell', state: 'starting' }))).toMatchObject({ tone: 'rest' })
    const at = (a: Partial<Agent>) => catStatus(mkAgent({ updated_at: 1000, ...a }), 1240)
    expect(at({ state: 'working' })).toBe('Working · 4m')
    expect(at({ state: 'working', waiting: ['coder'] })).toBe('Waiting for team · 4m')
    expect(at({ state: 'idle' })).toBe('Idle · 4m')
    expect(at({ state: 'idle', background: ['x'] })).toBe('In background · 4m')
    expect(at({ state: 'starting' })).toBe('No reports · 4m')
    const session = {
      id: 's', project: 'p', created_at: 1, updated_at: 1, state: 'working',
      team: { members: ['orchestrator', 'coder', 'tester', 'reviewer'].map((role) => ({ role, kind: 'claude' })) },
      agents: [
        mkAgent({ id: '1', role: 'orchestrator', state: 'idle' }),
        mkAgent({ id: '2', role: 'coder', state: 'working', waiting_cmd: 'npm test' }),
        mkAgent({ id: '3', role: 'tester', state: 'idle', background: ['npm run e2e'] }),
      ],
    } as Session
    const { cats } = buildLoungeScene([{ device: 'd', session }])
    expect(loungeSummary(cats)).toEqual({ asking: 0, working: 2, idle: 1, absent: 1 })
    expect(cats.find((c) => c.role === 'reviewer')?.status).toBe('Not started')
  })

  it('builds multi-level orchestra trees with live communication edges and standby/approval roles', () => {
    const now = 1_700_000_000
    const teamSession: Session = {
      id: 's-team',
      project: 'pixel-engine',
      title: 'Shader pipeline',
      created_at: now - 600,
      updated_at: now - 5,
      state: 'working',
      team: {
        members: [
          { role: 'orchestrator', kind: 'claude' },
          { role: 'tech-lead', kind: 'claude', reports_to: 'orchestrator' },
          { role: 'frontend', kind: 'agy', reports_to: 'tech-lead' },
          { role: 'backend', kind: 'opencode', reports_to: 'orchestrator' },
        ],
      },
      agents: [
        mkAgent({ id: 'a-orch', role: 'orchestrator', kind: 'claude', state: 'working', waiting: ['tech-lead'] }),
        mkAgent({ id: 'a-lead', role: 'tech-lead', kind: 'claude', state: 'working' }),
        mkAgent({ id: 'a-fe', role: 'frontend', kind: 'agy', state: 'working', task: 'Build sliders' }),
      ],
      handoffs: [
        { id: 'h1', session: 's-team', from: 'a-orch', by: 'orchestrator', to: 'a-lead', role: 'tech-lead', kind: 'claude', text: 'Coordinate UI', state: 'working', at: now - 60 },
        { id: 'h2', session: 's-team', from: 'a-lead', by: 'tech-lead', to: 'a-fe', role: 'frontend', kind: 'agy', text: 'Add sliders', state: 'done', at: now - 40, done_at: now - 3, files: ['a.ts'] },
        { id: 'h3', session: 's-team', from: 'a-orch', by: 'orchestrator', role: 'backend', kind: 'opencode', text: 'Stream tar.gz', state: 'approval', at: now - 10 },
      ],
    }

    const scene = buildLoungeScene([{ device: 'http://127.0.0.1:47800', session: teamSession }], { singleSession: true, nowSec: now })
    expect(scene.maxDepth).toBe(2)
    expect(scene.cats).toHaveLength(4)
    expect(scene.edges).toHaveLength(3)

    const orch = scene.cats.find((c) => c.role === 'orchestrator')!
    const lead = scene.cats.find((c) => c.role === 'tech-lead')!
    const fe = scene.cats.find((c) => c.role === 'frontend')!
    const be = scene.cats.find((c) => c.role === 'backend')!

    // Levels stack cleanly from top (depth 0) to bottom (depth 2)
    expect(orch.y).toBeLessThan(lead.y)
    expect(lead.y).toBeLessThan(fe.y)
    expect(be.standby).toBe(true)
    expect(be.needsApproval).toBe(true)
    expect(be.urgent).toBe(true)

    // Edges capture working (downward), returning (upward), and approval states
    expect(scene.edges.find((e) => e.id.endsWith('orchestrator>tech-lead'))?.state).toBe('working')
    expect(scene.edges.find((e) => e.id.endsWith('tech-lead>frontend'))?.state).toBe('returning')
    expect(scene.edges.find((e) => e.id.endsWith('orchestrator>backend'))?.state).toBe('approval')
  })

  it('partitions multiple sessions into non-overlapping studio zones and supports filtering', () => {
    const teamS: Session = {
      id: 's1',
      project: 'pixel-engine',
      title: 'Shader work',
      created_at: 1,
      updated_at: 20,
      state: 'working',
      team: {
        members: [
          { role: 'orchestrator', kind: 'claude' },
          { role: 'coder', kind: 'agy', reports_to: 'orchestrator' },
        ],
      },
      agents: [
        mkAgent({ id: 'a1', kind: 'claude', role: 'orchestrator', state: 'working' }),
        mkAgent({ id: 'a2', kind: 'agy', role: 'coder', state: 'working' }),
      ],
    }
    const soloS: Session = {
      id: 's2',
      project: 'mobile-app',
      title: 'Offline queue',
      created_at: 1,
      updated_at: 10,
      state: 'idle',
      agents: [mkAgent({ id: 'a3', kind: 'claude', state: 'idle' })],
    }

    const both = buildLoungeScene([
      { device: 'd1', session: teamS },
      { device: 'd1', session: soloS },
    ])
    expect(both.zones).toHaveLength(2)
    expect(both.zones[0].x2).toBeLessThan(both.zones[1].x1) // zero overlap between zones!
    expect(both.edges).toHaveLength(1) // team hierarchy edge preserved inside Home!

    const filtered = buildLoungeScene(
      [
        { device: 'd1', session: teamS },
        { device: 'd1', session: soloS },
      ],
      { filterSessionId: 'd1:s2' },
    )
    expect(filtered.zones).toHaveLength(1)
    expect(filtered.cats).toHaveLength(1)
    expect(filtered.cats[0].sessionId).toBe('s2')

    const pt = nextRoamSpot(filtered.cats[0], 3)
    expect(pt.x).toBeGreaterThanOrEqual(14)
    expect(pt.x).toBeLessThanOrEqual(86)
  })

  it('computes maxRowCount and dynamic canvas width so 8+ roles never overlap', () => {
    const members = [
      { role: 'orchestrator', kind: 'agy' },
      ...Array.from({ length: 8 }, (_, i) => ({
        role: `worker-${i + 1}`,
        kind: i % 2 === 0 ? 'claude' : 'agy',
        reports_to: 'orchestrator',
      })),
    ]
    const bigTeam: Session = {
      id: 's-big',
      project: 'demo',
      title: 'Large squad',
      created_at: 1,
      updated_at: 10,
      state: 'idle',
      team: { members },
      agents: [mkAgent({ id: 'a-orch', role: 'orchestrator', kind: 'agy', state: 'idle' })],
    }

    const scene = buildLoungeScene([{ device: 'd1', session: bigTeam }], { singleSession: true })
    expect(scene.maxRowCount).toBe(8)
    expect(loungeCanvasWidth(740, scene.maxRowCount)).toBe(8 * 124)
    expect(loungeCanvasWidth(1200, scene.maxRowCount)).toBe(1200)
    // Resting/standby cats carry no noisy Napping/Reading/Standby bubbles.
    for (const c of scene.cats) {
      expect(c.bubble).toBe('')
    }
  })

  it('gives 4 simultaneous Home team sessions wide enough canvas and safe right-edge clearance', () => {
    const mkTeamSession = (id: string, deep: boolean): Session => ({
      id,
      project: id,
      title: id,
      created_at: 1,
      updated_at: 10,
      state: 'idle',
      team: {
        members: deep
          ? [
              { role: 'orchestrator', kind: 'claude' },
              { role: 'lead', kind: 'agy', reports_to: 'orchestrator' },
              { role: 'coder', kind: 'opencode', reports_to: 'lead' },
            ]
          : [
              { role: 'orchestrator', kind: 'agy' },
              { role: 'backend', kind: 'claude', reports_to: 'orchestrator' },
              { role: 'frontend', kind: 'opencode', reports_to: 'orchestrator' },
            ],
      },
      agents: deep
        ? [
            mkAgent({ id: `${id}-1`, role: 'orchestrator', kind: 'claude', attention: true }),
            mkAgent({ id: `${id}-2`, role: 'lead', kind: 'agy', attention: true }),
            mkAgent({ id: `${id}-3`, role: 'coder', kind: 'opencode', attention: true }),
          ]
        : [
            mkAgent({ id: `${id}-1`, role: 'orchestrator', kind: 'agy', attention: true }),
            mkAgent({ id: `${id}-2`, role: 'backend', kind: 'claude', attention: true }),
            mkAgent({ id: `${id}-3`, role: 'frontend', kind: 'opencode', attention: true }),
          ],
    })

    const scene = buildLoungeScene([
      { device: 'd1', session: mkTeamSession('s1', true) },
      { device: 'd1', session: mkTeamSession('s2', false) },
      { device: 'd1', session: mkTeamSession('s3', false) },
      { device: 'd1', session: mkTeamSession('s4', false) },
    ])

    expect(scene.zones).toHaveLength(4)
    expect(scene.maxDepth).toBe(2)
    // Canvas expands beyond a typical 900px Home container so 4 multi-cat zones never clip.
    expect(loungeCanvasWidth(900, scene.maxRowCount)).toBeGreaterThan(900)
    // Rightmost cat stays well inside the right edge.
    const maxX = Math.max(...scene.cats.map((c) => c.x))
    expect(maxX).toBeLessThanOrEqual(91)
    // 3-level vertical gaps stay >= 26% apart so badges never overlap status text above.
    const s1 = scene.cats.filter((c) => c.sessionId === 's1').sort((a, b) => a.depth - b.depth)
    expect(s1[1].y - s1[0].y).toBeGreaterThanOrEqual(26)
    expect(s1[2].y - s1[1].y).toBeGreaterThanOrEqual(26)
  })
})
