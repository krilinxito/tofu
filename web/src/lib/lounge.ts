import type { Mood } from './mood'
import { kindLabel, waitingLabel } from './sessions'
import type { Agent, Session } from './types'

export type LoungeTone = 'work' | 'ask' | 'err' | 'done' | 'rest'

export interface LoungeCat {
  id: string
  device: string
  sessionId: string
  agentId?: string
  kind: string
  label: string
  sublabel: string
  mood: Mood
  bubble: string
  tone: LoungeTone
  x: number // percent 12..88
  y: number // percent 56..86
  roam: boolean // gentle patrolling between spots while active
  urgent: boolean
  dim?: boolean // preview / idle-only visual cue
}

// Curated cozy spots on the open wooden floor & central woven rug (never overlapping the wall).
const SPOTS: readonly [number, number][] = [
  [50, 72], // center of the woven rug
  [28, 70], // left sunlit floorboards
  [72, 70], // right near the low shelf
  [38, 82], // lower-left rug edge
  [62, 82], // lower-right rug edge
  [18, 78], // near the monstera plant
  [82, 76], // near the woven cushion
  [50, 60], // upper rug edge
  [26, 60], // upper-left floor
  [74, 60], // upper-right floor
  [42, 66],
  [58, 66],
]

const IDLE_VARIETY: readonly Mood[] = ['loaf', 'reading', 'sleepy']

function hashStr(s: string): number {
  let h = 2166136261
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

function capRole(r: string): string {
  return r ? r[0].toUpperCase() + r.slice(1) : ''
}

function clip(s: string, max = 26): string {
  const clean = s.replace(/\s+/g, ' ').trim()
  return clean.length <= max ? clean : clean.slice(0, max - 1) + '…'
}

export function catStateForAgent(
  a: Agent,
  opts: { night?: boolean; approvals?: number } = {},
): { mood: Mood; bubble: string; tone: LoungeTone; roam: boolean; urgent: boolean } {
  const approvals = opts.approvals ?? a.approvals ?? 0
  if (a.state === 'needs_input') {
    return { mood: 'surprised', bubble: 'Needs you!', tone: 'ask', roam: false, urgent: true }
  }
  if (approvals > 0) {
    return {
      mood: 'surprised',
      bubble: approvals === 1 ? 'Approve task?' : `${approvals} to approve`,
      tone: 'ask',
      roam: false,
      urgent: true,
    }
  }
  if (a.state === 'auth_required') {
    return { mood: 'grumpy', bubble: 'Sign in needed', tone: 'err', roam: false, urgent: true }
  }
  if (a.state === 'error') {
    return { mood: 'grumpy', bubble: 'Hit an error', tone: 'err', roam: false, urgent: true }
  }
  if (a.stopped || a.state === 'over_limit') {
    return { mood: 'sleepy', bubble: '5h cap · resting', tone: 'rest', roam: false, urgent: false }
  }
  if (a.state === 'starting') {
    return { mood: 'running', bubble: 'Waking up…', tone: 'work', roam: true, urgent: false }
  }
  if (a.state === 'working') {
    const w = waitingLabel(a)
    if (w) {
      return {
        mood: a.role === 'orchestrator' ? 'conductor' : 'thinking',
        bubble: clip(w, 24),
        tone: 'work',
        roam: false,
        urgent: false,
      }
    }
    if (a.waiting_cmd) {
      return { mood: 'thinking', bubble: clip(a.waiting_cmd, 24), tone: 'work', roam: false, urgent: false }
    }
    if (a.role === 'orchestrator') {
      return { mood: 'conductor', bubble: 'Directing team…', tone: 'work', roam: false, urgent: false }
    }
    return {
      mood: 'coding',
      bubble: a.task ? clip(a.task, 24) : 'Coding…',
      tone: 'work',
      roam: true,
      urgent: false,
    }
  }
  if (a.attention) {
    return { mood: 'happy', bubble: 'Finished!', tone: 'done', roam: false, urgent: false }
  }
  if (opts.night) {
    return { mood: 'night', bubble: 'Night watch', tone: 'rest', roam: false, urgent: false }
  }
  const idleMood = IDLE_VARIETY[hashStr(a.id) % IDLE_VARIETY.length]
  return {
    mood: idleMood,
    bubble: idleMood === 'sleepy' ? 'Napping' : idleMood === 'reading' ? 'Reading' : 'Ready',
    tone: 'rest',
    roam: false,
    urgent: false,
  }
}

export interface SessionSource {
  device: string
  session: Session
}

/** Places every live coding agent from the given sessions into the Cat Lounge. */
export function buildLoungeCats(sources: SessionSource[], opts: { night?: boolean; singleSession?: boolean } = {}): LoungeCat[] {
  const raw: { src: SessionSource; a: Agent }[] = []
  for (const src of sources) {
    if (src.session.ended_at) continue
    for (const a of src.session.agents) {
      if (a.state === 'ended') continue
      raw.push({ src, a })
    }
  }
  // Keep urgent and working cats first so they claim the prime center/front rug spots.
  raw.sort((l, r) => {
    const score = (a: Agent) =>
      a.state === 'needs_input' || (a.approvals ?? 0) > 0
        ? 0
        : a.state === 'error' || a.state === 'auth_required'
          ? 1
          : a.state === 'working' || a.state === 'starting'
            ? 2
            : a.attention
              ? 3
              : 4
    const d = score(l.a) - score(r.a)
    if (d !== 0) return d
    return l.a.id.localeCompare(r.a.id)
  })

  return raw.slice(0, SPOTS.length).map(({ src, a }, idx) => {
    const s = src.session
    const st = catStateForAgent(a, { night: opts.night || !!s.factory?.enabled })
    const [x, y] = SPOTS[idx]
    const label = a.role ? capRole(a.role) : kindLabel[a.kind] ?? a.kind
    const sublabel = opts.singleSession
      ? a.branch?.replace(/^tofu\//, '') || a.running?.model || ''
      : s.title || s.project
    return {
      id: `${src.device}:${s.id}:${a.id}`,
      device: src.device,
      sessionId: s.id,
      agentId: a.id,
      kind: a.kind,
      label,
      sublabel: clip(sublabel, 22),
      ...st,
      x,
      y,
    }
  })
}

/** Picks a gentle nearby floor destination for a roaming cat. */
export function nextRoamSpot(cat: LoungeCat, step: number): { x: number; y: number } {
  const h = hashStr(`${cat.id}:${step}`)
  const dx = ((h % 15) - 7) * 1.4
  const dy = (((h >>> 8) % 9) - 4) * 1.2
  return {
    x: Math.max(14, Math.min(86, Math.round((cat.x + dx) * 10) / 10)),
    y: Math.max(58, Math.min(86, Math.round((cat.y + dy) * 10) / 10)),
  }
}
