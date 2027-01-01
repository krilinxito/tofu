import { inBackground, kindLabel } from './sessions'
import type { AgentState } from './types'

// The cat's expressions (docs/brand/expressions, the user's artwork) and
// what each one means in the UI (DESIGN §13.0).
export type Mood =
  | 'happy'
  | 'sleepy'
  | 'surprised'
  | 'grumpy'
  | 'wink'
  | 'walking'
  | 'running'
  | 'stretch'
  | 'loaf'
  | 'coding'
  | 'thinking'
  | 'reading'
  | 'conductor'
  | 'night'
  | 'secret'
  | 'celebrate'
  | 'detective'
  | 'coffee'
  | 'shield'
  | 'gamer'
  | 'teacher'

export interface MoodInput {
  devices: { name: string; online: boolean | null }[]
  live: { device: string; id: string; agents: { kind: string; state: AgentState; attention: boolean; background?: string[] }[] }[]
  viewing?: boolean // a past session is open on screen while nothing runs
}

export interface HomeMood {
  mood: Mood
  line: string
  open?: { device: string; id: string } // the session the line points at
}

const trouble: Partial<Record<AgentState, string>> = {
  auth_required: 'needs you to sign in',
  over_limit: 'reached a limit',
  error: 'hit an error',
}

/** What the home screen's cat shows, most urgent first. */
export function homeMood(s: MoodInput): HomeMood {
  if (!s.devices.length) return { mood: 'wink', line: '' }
  if (s.devices.every((d) => d.online === null)) return { mood: 'stretch', line: 'Waking up…' }
  if (s.devices.every((d) => d.online === false)) {
    const names = s.devices.map((d) => d.name || 'device').join(', ')
    return { mood: 'grumpy', line: `Can’t reach ${names}` }
  }
  const agents = s.live.flatMap((x) => x.agents.filter((a) => a.state !== 'ended').map((a) => ({ ...a, at: x })))
  const label = (k: string) => kindLabel[k] ?? k

  const needs = agents.filter((a) => a.state === 'needs_input')
  if (needs.length) {
    const a = needs[0]
    const line = needs.length > 1 ? `${needs.length} agents need you` : `${label(a.kind)} needs you`
    return { mood: 'surprised', line, open: { device: a.at.device, id: a.at.id } }
  }
  const bad = agents.find((a) => trouble[a.state])
  if (bad) return { mood: 'grumpy', line: `${label(bad.kind)} ${trouble[bad.state]}`, open: { device: bad.at.device, id: bad.at.id } }

  // Waiting for a command or its team is part of the work: the cat only rests
  // when nobody is at anything.
  const working = agents.filter((a) => a.state === 'working').length
  const background = agents.filter((a) => inBackground(a).length).length
  const done = agents.filter((a) => a.attention && !inBackground(a).length)
  if (done.length) {
    const a = done[0]
    const line = done.length > 1 ? `${done.length} agents finished` : `${label(a.kind)} finished`
    if (working + background) return { mood: 'walking', line: `${line} · ${working + background} working`, open: { device: a.at.device, id: a.at.id } }
    return { mood: 'happy', line, open: { device: a.at.device, id: a.at.id } }
  }

  if (working) return { mood: 'walking', line: working > 1 ? `${working} agents working` : '1 agent working' }
  if (background) return { mood: 'thinking', line: background > 1 ? `${background} running in the background` : 'Running in the background' }
  if (s.live.length) return { mood: 'loaf', line: s.live.length > 1 ? `${s.live.length} sessions, all idle` : '1 session, idle' }
  if (s.viewing) return { mood: 'reading', line: 'Viewing history' }
  return { mood: 'sleepy', line: 'Nothing running' }
}
