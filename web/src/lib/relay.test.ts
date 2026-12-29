import { describe, expect, it, vi } from 'vitest'
import type { Daemon } from './api'
import {
  collectInbox,
  completeRemoteHandoff,
  dispatchRemoteHandoff,
  findTargetDevice,
  RemoteRelaySupervisor,
} from './relay'
import type { Dev } from './state.svelte'
import type { Agent, DeviceInfo, Handoff, Project, Session } from './types'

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

function makeHandoff(over: Partial<Handoff> = {}): Handoff {
  return {
    id: 'h1',
    session: 's1',
    from: 'a0',
    by: 'orchestrator',
    role: 'worker',
    kind: 'agy',
    text: 'Do the work',
    state: 'approval',
    at: 100,
    ...over,
  }
}

function makeSession(device: string, over: Partial<Session> = {}) {
  return {
    id: 's1',
    project: 'tofu',
    title: 'Main session',
    created_at: 100,
    updated_at: 100,
    state: 'working' as const,
    agents: [],
    handoffs: [],
    ...over,
    device,
  }
}

function makeInfo(over: Partial<DeviceInfo> = {}): DeviceInfo {
  return {
    name: 'dev',
    os: 'windows',
    version: '1.0.0',
    tags: null,
    mux: 'psmux',
    agents: ['claude', 'agy'],
    url: '',
    ...over,
  }
}

function makeDev(over: Partial<Dev> = {}): Dev {
  const url = over.url ?? 'http://127.0.0.1:47800'
  return {
    url,
    name: 'local',
    api: {} as Daemon,
    online: true,
    error: '',
    info: makeInfo({ name: over.name ?? 'local' }),
    sessions: [],
    projects: null,
    live: true,
    seenAt: 1000,
    ...over,
  }
}

describe('findTargetDevice', () => {
  const laptop = makeDev({
    url: 'https://laptop.ts.net',
    name: 'Laptop',
    online: true,
    info: makeInfo({ name: 'Laptop-Pro', tags: ['mobile', 'mac'] }),
  })
  const workstation = makeDev({
    url: 'https://pc.ts.net',
    name: 'Workstation',
    online: true,
    info: makeInfo({ name: 'Workstation', tags: ['GPU', 'linux'] }),
  })
  const offlineGpu = makeDev({
    url: 'https://offline.ts.net',
    name: 'OldRig',
    online: false,
    info: makeInfo({ name: 'OldRig', tags: ['gpu', 'rig'] }),
  })
  const unchecked = makeDev({
    url: 'https://unknown.ts.net',
    name: 'Pending',
    online: null,
    info: makeInfo({ name: 'Pending', tags: ['pending'] }),
  })

  const devices = [offlineGpu, unchecked, laptop, workstation]

  it('matches online devices by d.name or d.info.name case-insensitively', () => {
    expect(findTargetDevice(devices, 'workstation')).toBe(workstation)
    expect(findTargetDevice(devices, 'LAPTOP')).toBe(laptop)
    expect(findTargetDevice(devices, 'laptop-pro')).toBe(laptop)
  })

  it('matches online devices by tag case-insensitively', () => {
    expect(findTargetDevice(devices, 'gpu')).toBe(workstation)
    expect(findTargetDevice(devices, 'MAC')).toBe(laptop)
  })

  it('skips offline and unchecked devices', () => {
    expect(findTargetDevice(devices, 'OldRig')).toBeUndefined()
    expect(findTargetDevice(devices, 'rig')).toBeUndefined()
    expect(findTargetDevice(devices, 'Pending')).toBeUndefined()
    expect(findTargetDevice(devices, 'pending')).toBeUndefined()
    expect(findTargetDevice(devices, '')).toBeUndefined()
  })
})

describe('collectInbox', () => {
  it('collects actionable items across devices, filters ended/closed, and sorts by urgency then newest first', () => {
    const gpuDev = makeDev({
      url: 'https://gpu.ts.net',
      name: 'GPU-Box',
      online: true,
      info: makeInfo({ name: 'GPU-Box', tags: ['gpu'] }),
      sessions: [
        makeSession('https://gpu.ts.net', {
          id: 's-gpu',
          agents: [
            makeAgent({ id: 'a-attn-old', state: 'idle', attention: true, updated_at: 200 }),
            makeAgent({ id: 'a-ended', state: 'ended', attention: true, updated_at: 999 }),
            makeAgent({ id: 'a-ask-new', state: 'needs_input', attention: true, updated_at: 500 }),
          ],
          handoffs: [
            makeHandoff({ id: 'h-appr-old', state: 'approval', at: 150 }),
            makeHandoff({ id: 'h-done', state: 'done', device: 'gpu', at: 900 }),
          ],
        }),
        makeSession('https://gpu.ts.net', {
          id: 's-ended',
          ended_at: 800,
          agents: [makeAgent({ id: 'a-in-ended', state: 'needs_input', updated_at: 999 })],
          handoffs: [makeHandoff({ id: 'h-in-ended', state: 'approval', at: 999 })],
        }),
      ],
    })

    const laptopDev = makeDev({
      url: 'https://laptop.ts.net',
      name: 'Laptop',
      online: true,
      info: makeInfo({ name: 'Laptop', tags: ['mac'] }),
      sessions: [
        makeSession('https://laptop.ts.net', {
          id: 's-lap',
          agents: [
            makeAgent({ id: 'a-ask-old', state: 'needs_input', updated_at: 300 }),
            makeAgent({ id: 'a-attn-new', state: 'idle', attention: true, updated_at: 600 }),
          ],
          handoffs: [
            makeHandoff({ id: 'h-appr-new', state: 'approval', at: 400 }),
            makeHandoff({ id: 'h-rem-ready', state: 'remote', device: 'gpu', at: 350 }),
            makeHandoff({
              id: 'h-rem-working',
              state: 'working',
              device: 'missing-box',
              remote_session: 'rs-1',
              remote_agent: 'ra-1',
              at: 450,
            }),
            makeHandoff({ id: 'h-local-working', state: 'working', at: 700 }),
          ],
        }),
      ],
    })

    const items = collectInbox([gpuDev, laptopDev])

    expect(
      items.map((it) =>
        `${it.kind}:${it.kind === 'approval' || it.kind === 'remote' ? it.handoff.id : it.kind === 'team_start' ? it.request.id : it.agent.id}`,
      ),
    ).toEqual([
      'approval:h-appr-new',
      'approval:h-appr-old',
      'remote:h-rem-working',
      'remote:h-rem-ready',
      'needs_input:a-ask-new',
      'needs_input:a-ask-old',
      'attention:a-attn-new',
      'attention:a-attn-old',
    ])

    // Pending temporary-team activation requests appear at approval urgency.
    const reqDev = makeDev({
      name: 'pc',
      url: 'https://pc.ts.net',
      sessions: [
        makeSession('https://pc.ts.net', {
          id: 's-req',
          team_request: {
            id: 'tr-1',
            session: 's-req',
            agent: 'a-1',
            blueprint: 'PR Review',
            team: { members: [{ role: 'orchestrator', kind: 'claude' }, { role: 'worker', kind: 'agy' }] },
            state: 'pending',
            at: 900,
          },
          agents: [makeAgent({ id: 'a-1', state: 'working' })],
        }),
      ],
    })
    expect(collectInbox([reqDev]).map((it) => (it.kind === 'team_start' ? `${it.kind}:${it.request.blueprint}` : it.kind))).toEqual([
      'team_start:PR Review',
    ])

    const remReady = items.find((it) => it.kind === 'remote' && it.handoff.id === 'h-rem-ready')
    expect(remReady?.kind === 'remote' && remReady.target).toBe(gpuDev)

    const remMissing = items.find((it) => it.kind === 'remote' && it.handoff.id === 'h-rem-working')
    expect(remMissing?.kind === 'remote' && remMissing.target).toBeUndefined()
  })
})

describe('dispatchRemoteHandoff & completeRemoteHandoff', () => {
  it('picks matching project on target device, else fallback, and relays working state', async () => {
    const relayHandoff = vi.fn().mockResolvedValue({})
    const createSession = vi.fn().mockResolvedValue({
      session: {
        id: 'rs-42',
        project: 'tofu',
        title: 'Remote · gpu-worker',
        created_at: 1,
        updated_at: 1,
        state: 'starting',
        agents: [makeAgent({ id: 'ra-9', session: 'rs-42' })],
      },
    })

    const sourceDev = makeDev({
      url: 'https://laptop.ts.net',
      name: 'Laptop',
      api: { relayHandoff } as unknown as Daemon,
    })
    const targetDev = makeDev({
      url: 'https://pc.ts.net',
      name: 'PC',
      projects: [{ id: 'tofu', name: 'tofu', root: '/tofu', source: 'api', vcs: 'git', remote: '', created_at: 1 } satisfies Project],
      api: { createSession } as unknown as Daemon,
    })

    const session = makeSession(sourceDev.url, { id: 's-1', project: 'tofu' })
    const handoff = makeHandoff({ id: 'h-1', role: 'gpu-worker', kind: 'agy', text: 'Train model', state: 'remote', device: 'PC' })

    const res = await dispatchRemoteHandoff(sourceDev, session, handoff, targetDev)
    expect(res).toEqual({ remoteSessionId: 'rs-42', remoteAgentId: 'ra-9' })
    expect(createSession).toHaveBeenCalledWith({
      project: 'tofu',
      title: 'Remote · gpu-worker',
      agent: 'agy',
      task: 'Train model',
    })
    expect(relayHandoff).toHaveBeenCalledWith('s-1', 'h-1', {
      state: 'working',
      remote_session: 'rs-42',
      remote_agent: 'ra-9',
    })

    // Falls back to 'scratch' when target does not have the project
    const otherSession = makeSession(sourceDev.url, { id: 's-2', project: 'unknown-proj' })
    await dispatchRemoteHandoff(sourceDev, otherSession, handoff, targetDev)
    expect(createSession).toHaveBeenLastCalledWith({
      project: 'scratch',
      title: 'Remote · gpu-worker',
      agent: 'agy',
      task: 'Train model',
    })

    // Preserves role model, effort, mode and prepends role brief when present on session.team
    const teamSession = makeSession(sourceDev.url, {
      id: 's-3',
      project: 'tofu',
      team: {
        members: [
          { role: 'orchestrator', kind: 'claude' },
          { role: 'gpu-worker', kind: 'agy', model: 'gemini-4-neon-medium', effort: 'medium', mode: 'accept-edits', brief: 'You are gpu-worker.' },
        ],
      },
    })
    await dispatchRemoteHandoff(sourceDev, teamSession, handoff, targetDev)
    expect(createSession).toHaveBeenLastCalledWith({
      project: 'tofu',
      title: 'Remote · gpu-worker',
      agent: 'agy',
      model: 'gemini-4-neon-medium',
      effort: 'medium',
      mode: 'accept-edits',
      task: 'You are gpu-worker.\n\nTrain model',
    })
  })

  it('completes remote handoff when remote agent is idle or ended and extracts last assistant text', async () => {
    const relayHandoff = vi.fn().mockResolvedValue({})
    const transcript = vi.fn().mockResolvedValue({
      items: [
        { id: '1', kind: 'user', text: 'Train model' },
        { id: '2', kind: 'text', text: 'First answer' },
        { id: '3', kind: 'tool', text: 'ran python' },
        { id: '4', kind: 'text', text: 'Training complete, loss=0.02' },
      ],
      start: 0,
      end: 4,
      conversation: 'c1',
      reset: false,
    })

    const sourceDev = makeDev({
      url: 'https://laptop.ts.net',
      name: 'Laptop',
      api: { relayHandoff } as unknown as Daemon,
    })
    const targetDev = makeDev({
      url: 'https://pc.ts.net',
      name: 'PC',
      sessions: [
        makeSession('https://pc.ts.net', {
          id: 'rs-42',
          agents: [makeAgent({ id: 'ra-9', session: 'rs-42', state: 'working' })],
        }),
      ],
      api: { transcript } as unknown as Daemon,
    })

    const session = makeSession(sourceDev.url, { id: 's-1' })
    const handoff = makeHandoff({
      id: 'h-1',
      state: 'working',
      device: 'PC',
      remote_session: 'rs-42',
      remote_agent: 'ra-9',
    })

    // Still working -> false
    expect(await completeRemoteHandoff(sourceDev, session, handoff, targetDev)).toBe(false)
    expect(relayHandoff).not.toHaveBeenCalled()

    // Now idle -> true with last assistant text
    targetDev.sessions[0].agents[0].state = 'idle'
    expect(await completeRemoteHandoff(sourceDev, session, handoff, targetDev)).toBe(true)
    expect(relayHandoff).toHaveBeenCalledWith('s-1', 'h-1', {
      state: 'done',
      reply: 'Training complete, loss=0.02',
    })

    // Ended with empty transcript -> fallback reply + state 'ended'
    transcript.mockResolvedValueOnce({ items: [], start: 0, end: 0, conversation: '', reset: false })
    targetDev.sessions[0].agents[0].state = 'ended'
    expect(await completeRemoteHandoff(sourceDev, session, handoff, targetDev)).toBe(true)
    expect(relayHandoff).toHaveBeenLastCalledWith('s-1', 'h-1', {
      state: 'ended',
      reply: 'Completed on PC',
    })
  })
})

describe('RemoteRelaySupervisor', () => {
  it('deduplicates concurrent SSE ticks, respects opt-in, and auto-syncs completion', async () => {
    let resolveCreate!: (v: unknown) => void
    const createSession = vi.fn().mockImplementation(
      () =>
        new Promise((res) => {
          resolveCreate = res
        }),
    )
    const relayHandoff = vi.fn().mockResolvedValue({})
    const transcript = vi.fn().mockResolvedValue({
      items: [{ id: '1', kind: 'text', text: 'Done on GPU box' }],
      start: 0,
      end: 1,
      conversation: 'c1',
      reset: false,
    })

    const sourceDev = makeDev({
      url: 'https://laptop.ts.net',
      name: 'Laptop',
      api: { relayHandoff } as unknown as Daemon,
      sessions: [
        makeSession('https://laptop.ts.net', {
          id: 's-1',
          project: 'tofu',
          handoffs: [makeHandoff({ id: 'h-rem', role: 'gpu', kind: 'agy', state: 'remote', device: 'PC' })],
        }),
      ],
    })
    const targetDev = makeDev({
      url: 'https://pc.ts.net',
      name: 'PC',
      projects: [{ id: 'tofu', name: 'tofu', root: '/tofu', source: 'api', vcs: 'git', remote: '', created_at: 1 } satisfies Project],
      api: { createSession, transcript } as unknown as Daemon,
      sessions: [],
    })

    const sup = new RemoteRelaySupervisor()

    // Opted out -> does nothing.
    expect(sup.tick([sourceDev, targetDev], () => false)).toHaveLength(0)
    expect(createSession).not.toHaveBeenCalled()

    // Opted in -> two rapid SSE ticks only spawn ONE remote session.
    const t1 = sup.tick([sourceDev, targetDev], () => true)
    const t2 = sup.tick([sourceDev, targetDev], () => true)
    expect(t1).toHaveLength(1)
    expect(t2).toHaveLength(0)
    expect(createSession).toHaveBeenCalledTimes(1)

    resolveCreate({
      session: {
        id: 'rs-7',
        project: 'tofu',
        title: 'Remote · gpu',
        created_at: 1,
        updated_at: 1,
        state: 'working',
        agents: [makeAgent({ id: 'ra-7', session: 'rs-7', state: 'working' })],
      },
    })
    await Promise.all(t1)
    expect(relayHandoff).toHaveBeenCalledWith('s-1', 'h-rem', {
      state: 'working',
      remote_session: 'rs-7',
      remote_agent: 'ra-7',
    })

    // Simulate remote handoff now working and remote agent finished (idle).
    sourceDev.sessions[0].handoffs = [
      makeHandoff({
        id: 'h-rem',
        role: 'gpu',
        kind: 'agy',
        state: 'working',
        device: 'PC',
        remote_session: 'rs-7',
        remote_agent: 'ra-7',
      }),
    ]
    targetDev.sessions = [
      makeSession('https://pc.ts.net', {
        id: 'rs-7',
        agents: [makeAgent({ id: 'ra-7', session: 'rs-7', state: 'idle' })],
      }),
    ]

    const completed: string[] = []
    const syncTasks = sup.tick([sourceDev, targetDev], () => true, {
      onCompleted: (_s, _d, h) => completed.push(h.id),
    })
    expect(syncTasks).toHaveLength(1)
    await Promise.all(syncTasks)
    expect(completed).toEqual(['h-rem'])
    expect(relayHandoff).toHaveBeenLastCalledWith('s-1', 'h-rem', {
      state: 'done',
      reply: 'Done on GPU box',
    })
  })
})
