import type { Agent, AgentState, Session } from './types'

export interface DeviceSession extends Session {
  device: string // the paired device's url
}

/** Live sessions first (most recently active first), then history. */
export function sortSessions(xs: DeviceSession[]): { live: DeviceSession[]; history: DeviceSession[] } {
  const byRecent = (a: DeviceSession, b: DeviceSession) => b.updated_at - a.updated_at || b.created_at - a.created_at
  return {
    live: xs.filter((s) => !s.ended_at).sort(byRecent),
    history: xs.filter((s) => !!s.ended_at).sort((a, b) => (b.ended_at ?? 0) - (a.ended_at ?? 0)),
  }
}

/** When a session last changed: its end, or its last activity. */
export const lastActive = (s: Session) => s.ended_at || s.updated_at || s.created_at

/** A project of a device with its sessions, for the sidebar's running sessions. */
export interface ProjectGroup {
  key: string // device + project, unique across devices
  device: string
  project: string
  name: string
  sessions: DeviceSession[] // live first, each part newest first
  live: number
  attention: boolean
  last: number // newest activity, 0 without sessions
}

/** Groups sessions under their projects: the projects with the newest
 * activity first, then the ones without sessions by name. Projects a device
 * didn't list (not loaded yet, or removed) still get a group of their own. */
export function groupByProject(xs: DeviceSession[], projects: { device: string; id: string; name: string }[]): ProjectGroup[] {
  const groups = new Map<string, ProjectGroup>()
  const group = (device: string, project: string, name = '') => {
    const key = `${device} ${project}`
    let g = groups.get(key)
    if (!g) groups.set(key, (g = { key, device, project, name: name || project, sessions: [], live: 0, attention: false, last: 0 }))
    return g
  }
  for (const p of projects) group(p.device, p.id, p.name)
  const { live, history } = sortSessions(xs)
  for (const s of [...live, ...history]) {
    const g = group(s.device, s.project)
    g.sessions.push(s)
    g.live += s.ended_at ? 0 : 1
    g.attention ||= !s.ended_at && s.agents.some((a) => a.attention)
    g.last = Math.max(g.last, lastActive(s))
  }
  return [...groups.values()].sort((a, b) => b.last - a.last || a.name.localeCompare(b.name))
}

export const liveAgents = (s: Session): Agent[] => s.agents.filter((a) => a.state !== 'ended')

export const kindLabel: Record<string, string> = { claude: 'Claude Code', agy: 'Antigravity', shell: 'Shell' }
export const kindShort: Record<string, string> = { claude: 'cc', agy: 'agy', shell: 'sh' }

export const stateLabel: Record<AgentState | 'empty', string> = {
  starting: 'Starting',
  idle: 'Idle',
  working: 'Working',
  needs_input: 'Needs you',
  error: 'Error',
  auth_required: 'Sign-in needed',
  over_limit: 'Over budget',
  ended: 'Ended',
  empty: 'No agents',
}

/** The roles an agent of a team waits for while it sits in `tofu team wait`:
 *  it is working by its state, but only waiting on its team (DESIGN §9.7). */
export const waitsFor = (a: Pick<Agent, 'state' | 'waiting'>): string[] =>
  a.state === 'working' && a.waiting?.length ? a.waiting : []

const roleName = (r: string) => r[0].toUpperCase() + r.slice(1)

/** "Waiting for Frontend, Reviewer". */
export const waitingText = (roles: string[]) => `Waiting for ${roles.map(roleName).join(', ')}`

/** An agent's state in words, waiting on its team included. */
export function agentStateText(a: Pick<Agent, 'state' | 'waiting'>): string {
  const w = waitsFor(a)
  return w.length ? waitingText(w) : (stateLabel[a.state] ?? a.state)
}

/** A session that only works because its agents wait on each other: every
 *  working agent waits on its team. (Its workers then work, so this holds
 *  only between a handoff and its agent's start, or while one is stuck.) */
export function sessionWaits(s: Session): boolean {
  const working = liveAgents(s).filter((a) => a.state === 'working')
  return working.length > 0 && working.every((a) => waitsFor(a).length > 0)
}

export function sessionTitle(s: Session): string {
  if (s.title) return s.title
  const kinds = [...new Set(s.agents.map((a) => kindShort[a.kind] ?? a.kind))]
  return kinds.length ? `${s.project} · ${kinds.join(' + ')}` : s.project
}

export function ago(unix: number, now = Date.now() / 1000): string {
  const d = Math.max(0, now - unix)
  if (d < 60) return 'now'
  if (d < 3600) return `${Math.floor(d / 60)}m`
  if (d < 86400) return `${Math.floor(d / 3600)}h`
  return `${Math.floor(d / 86400)}d`
}

export function since(unix: number, now?: number): string {
  const t = ago(unix, now)
  return t === 'now' ? 'just now' : `${t} ago`
}
