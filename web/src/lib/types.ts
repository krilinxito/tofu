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

/** Another of the user's computers on their tailnet. */
export interface Peer {
  name: string
  url: string
  os: string
  online: boolean
  tofu: boolean // a daemon answers there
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

/** Runs inside an agent's own process; read-only in Tofu (DESIGN §9.5). */
export interface Subagent {
  id: string
  type: string
  description: string
  state: 'working' | 'ended' | string
  started_at: number
  ended_at?: number
}

export interface Agent {
  id: string
  session: string
  kind: string
  state: AgentState
  attention: boolean // finished a turn the user hasn't looked at
  subagents?: Subagent[]
  mux_session: string
  mux_window: string
  mux_pane: string
  cwd: string
  created_at: number
  updated_at: number
  ended_at?: number
  resumable?: boolean // ended, and its conversation can be continued
}

/** One entry of a conversation (daemon/internal/agent/transcript.go). */
export interface Item {
  id: string
  kind: 'user' | 'text' | 'thinking' | 'tool' | 'result' | 'note' | string
  at?: number // unix ms
  text?: string
  cut?: boolean // the text was shortened
  images?: number // fetched one by one (Daemon.image)
  files?: number // attachments that can't be shown
  ref?: string // joins a call and its result
  error?: boolean
  tool?: Tool
}

export interface Tool {
  name: string
  kind: 'run' | 'read' | 'edit' | 'write' | 'search' | 'web' | 'agent' | 'ask' | 'plan' | 'steps' | 'internal' | 'other' | string
  title?: string
  detail?: string
  edits?: { old: string; new: string }[]
  questions?: { text: string; options: string[] | null }[]
}

/** Where a conversation stands: its goal (Claude's /goal) and the agent's
 *  own list of steps. */
export interface Progress {
  goal?: { text: string; state: 'active' | 'met' | 'failed' | string; reason?: string }
  steps?: { title: string; state: 'pending' | 'in_progress' | 'completed' | string }[]
}

export interface TranscriptPage {
  items: Item[]
  start: number
  end: number
  conversation: string // '' = the agent hasn't started one
  reset: boolean // start over: the agent is in another conversation
  progress?: Progress // as of now; not in older pages
}

/** A question an agent shows in its terminal, read from its screen. */
export interface Prompt {
  id: string
  title?: string
  body?: string
  multi: boolean
  options: PromptOption[]
  submit?: string // label for "done choosing"
}

export interface PromptOption {
  label: string
  detail?: string
  check?: boolean
  checked?: boolean
  input?: boolean
}

export interface Answer {
  id: string
  option?: number
  text?: string
  submit?: boolean
  cancel?: boolean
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

/** One page of the folder picker (ADR 0006): folder names only. */
export interface DirListing {
  home: string
  path: string // relative to home, '/'-separated
  abs: string
  parent: string
  top: boolean
  dirs: { name: string; path: string; abs: string; git: boolean }[]
}

export interface Entry {
  name: string
  path: string
  type: 'dir' | 'file'
  size: number
  mtime: number
  secret?: boolean
}

export interface NotifySettings {
  on: boolean
  url: string // the ntfy server
  topic: string // works like a password
  details: boolean
  idle_after_minutes: number
}

/** What the user can change on a device (daemon/internal/settings). */
export interface DeviceSettings {
  notify: NotifySettings
  power: { keep_awake: boolean; release_after_minutes: number }
  status: { awake: boolean; awake_error?: string; notify_error?: string }
}

export interface SettingsPatch {
  notify?: Partial<Pick<NotifySettings, 'on' | 'url' | 'topic' | 'details'>>
  power?: { keep_awake?: boolean }
}

/** A secret file without its values (daemon/internal/files/secrets.go). */
export interface SecretFile {
  etag: string
  editable: boolean
  binary?: boolean
  lines: SecretLine[]
}

export interface SecretLine {
  id: number
  kind: 'value' | 'hidden' | 'text' | string
  key?: string
  text?: string
  off?: boolean // commented out
  empty?: boolean
}

export type SecretChange = { line: number; value: string } | { line: number; remove: true } | { key: string; value: string }
