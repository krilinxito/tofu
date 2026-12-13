// Shapes returned by the daemon API (daemon/internal/api, DESIGN §11).

export type AgentState =
  | 'starting'
  | 'idle'
  | 'working'
  | 'needs_input'
  | 'error'
  | 'auth_required'
  | 'over_limit'
  | 'ended'

export type SessionState = AgentState | 'empty'

export interface DeviceInfo {
  name: string
  os: string
  version: string
  tags: string[] | null
  mux: string
  agents: string[]
  url: string // tailnet https address, '' if unknown
}

export interface Project {
  id: string
  name: string
  root: string
  source: 'builtin' | 'config' | 'api' | string
  vcs: string
  remote: string
  created_at: number
}

export interface Agent {
  id: string
  session: string
  kind: string
  state: AgentState
  attention: boolean
  mux_session: string
  mux_window: string
  mux_pane: string
  cwd: string
  created_at: number
  updated_at: number
  ended_at?: number
}

export interface Session {
  id: string
  project: string
  title: string
  created_at: number
  updated_at: number
  ended_at?: number
  state: SessionState
  agents: Agent[]
}

export interface Entry {
  name: string
  path: string
  type: 'dir' | 'file'
  size: number
  mtime: number
  secret?: boolean
}
