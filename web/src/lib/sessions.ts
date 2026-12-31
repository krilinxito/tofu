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

export interface AgentKindCount {
  kind: string
  count: number
  busy: boolean
}

/** Groups agents by kind (preserving first-seen order) with count and busy flag,
 *  so session rows render `[logo] ×2` instead of repeating icons. */
export function summarizeAgents(
  agents: Pick<Agent, 'kind' | 'state' | 'waiting' | 'background'>[],
  away = false,
): AgentKindCount[] {
  const out: AgentKindCount[] = []
  const byKind = new Map<string, AgentKindCount>()
  for (const a of agents) {
    const busy = isBusy(a) && a.state !== 'starting' && !waitsFor(a).length && !away
    let g = byKind.get(a.kind)
    if (!g) {
      g = { kind: a.kind, count: 0, busy: false }
      byKind.set(a.kind, g)
      out.push(g)
    }
    g.count++
    if (busy) g.busy = true
  }
  return out
}

export const kindLabel: Record<string, string> = {
  claude: 'Claude Code',
  agy: 'Antigravity',
  opencode: 'OpenCode',
  codex: 'Codex',
  shell: 'Shell',
}
export const kindShort: Record<string, string> = {
  claude: 'cc',
  agy: 'agy',
  opencode: 'oc',
  codex: 'cx',
  shell: 'sh',
}

/** Agents with a structured transcript reader (claude, agy, or any ACP agent). */
export const hasReader = (a: string | { kind: string; runtime?: string }): boolean => {
  if (typeof a !== 'string') {
    if (a.runtime === 'acp') return true
    return a.kind === 'claude' || a.kind === 'agy'
  }
  return a === 'claude' || a === 'agy'
}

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

/** The command or tool a working agent is running, '' if none. */
export const runningCommand = (a: Pick<Agent, 'state' | 'waiting_cmd'>): string =>
  a.state === 'working' && a.waiting_cmd ? a.waiting_cmd : ''

/** What goes on running after the agent ended its turn: it isn't resting. */
export const inBackground = (a: Pick<Agent, 'state' | 'background'>): string[] => (a.state === 'idle' && a.background) || []

/** Whether an agent is getting something done, by itself or in the background. */
export const isBusy = (a: Pick<Agent, 'state' | 'background'>): boolean =>
  a.state === 'working' || a.state === 'starting' || inBackground(a).length > 0

const roleName = (r: string) => r[0].toUpperCase() + r.slice(1)

/** "Waiting for Frontend, Reviewer". */
export const waitingText = (roles: string[]) => `Waiting for ${roles.map(roleName).join(', ')}`

/** Whom a working agent waits for, '' if it does something itself. */
export function waitingLabel(a: Pick<Agent, 'state' | 'waiting'>): string {
  const roles = waitsFor(a)
  return roles.length ? waitingText(roles) : ''
}

/** "Running: npm test". */
export const runningText = (cmd: string) => (cmd === 'command' ? 'Running a command' : `Running: ${cmd}`)

/** "In background: npm test, npm run dev". */
export const backgroundText = (tasks: string[]) => (tasks.length ? `In background: ${tasks.join(', ')}` : '')

/** Since when a working agent shows no progress, 0 if it does: it may be stuck. */
export const quietSince = (a: Pick<Agent, 'state' | 'quiet_since'>): number => (a.state === 'working' && a.quiet_since) || 0

type Doing = Pick<Agent, 'state' | 'waiting' | 'waiting_cmd' | 'background' | 'quiet_since'>

/** What an agent is doing, in words. */
export function agentStateText(a: Doing): string {
  const cmd = runningCommand(a)
  if (quietSince(a)) return 'May be stuck'
  return waitingLabel(a) || (cmd && runningText(cmd)) || backgroundText(inBackground(a)) || stateLabel[a.state] || a.state
}

/** Whether any of a session's agents is getting something done. */
export const sessionBusy = (s: Session): boolean => liveAgents(s).some((a) => a.kind !== 'shell' && isBusy(a))

/** What a session's only busy agent is doing, or how many of them are. */
export function sessionDoing(s: Session): string {
  const busy = liveAgents(s).filter((a) => a.kind !== 'shell' && isBusy(a))
  return busy.length === 1 ? agentStateText(busy[0]) : busy.length ? `${busy.length} agents working` : ''
}

/** A session that only works because its agents wait for their team. */
export function sessionWaits(s: Session): boolean {
  const working = liveAgents(s).filter((a) => a.state === 'working')
  return working.length > 0 && working.every((a) => waitsFor(a).length > 0)
}

/** What a live session is up to, in a word or two. */
export function sessionStatus(s: Session): { text: string; tone: 'ask' | 'done' | 'bad' | '' } | null {
  const live = liveAgents(s)
  const has = (state: string) => live.some((a) => a.state === state)
  if (has('needs_input') || live.some((a) => a.approvals)) return { text: 'Needs you', tone: 'ask' }
  if (has('auth_required')) return { text: 'Sign in', tone: 'ask' }
  if (has('error')) return { text: 'Error', tone: 'bad' }
  if (has('over_limit') || live.some((a) => a.stopped)) return { text: 'At its limit', tone: 'bad' }
  if (live.some((a) => quietSince(a))) return { text: 'May be stuck', tone: 'bad' }
  if (has('working')) return { text: sessionWaits(s) ? 'Waiting' : 'Working', tone: '' }
  if (live.some((a) => a.attention && !inBackground(a).length)) return { text: 'Finished', tone: 'done' }
  if (live.some((a) => inBackground(a).length)) return { text: 'In background', tone: '' }
  return null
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
