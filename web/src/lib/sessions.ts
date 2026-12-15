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
