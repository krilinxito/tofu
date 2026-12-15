import { kindLabel, sessionTitle, type DeviceSession } from './sessions'
import type { Agent } from './types'

// What the desktop app tells as Windows notifications (DESIGN §14.1). Like the
// daemon's own rules for the phone, it looks at the sessions instead of
// reacting to each event, so what resolves itself says nothing.

/** Hides states that resolve themselves right away. */
const SETTLE = 3000
/** A shorter turn isn't worth an interruption when it ends. */
const LONG_TURN = 30_000

const SAYS = {
  needs: 'needs you',
  auth: 'needs you to sign in',
  limit: 'reached its budget',
  error: 'hit an error',
  done: 'finished',
  budget: 'is past its budget warning',
}
type Kind = keyof typeof SAYS

export interface Notice {
  session: string // a new one for the same session replaces the last
  title: string
  body: string
}

interface Memory {
  event: string // '' = nothing to tell
  kind: Kind | ''
  from: number // when it was first seen
  told: boolean
  turnAt: number // when the running turn started, 0 = none
  worked: number // how long the last turn took
}

function kindOf(a: Agent): Kind | '' {
  if (a.state === 'needs_input') return 'needs'
  if (a.state === 'auth_required') return 'auth'
  if (a.state === 'over_limit') return 'limit'
  if (a.state === 'error') return 'error'
  if (a.attention) return 'done'
  return a.alert ? 'budget' : ''
}

export class Notices {
  #agents = new Map<string, Memory>()
  #devices = new Set<string>()
  #shown = new Set<string>() // sessions with a notice on display

  /** Compares the sessions with what was known. `watching` = the user has
   *  Tofu in front of them and needs no notice. */
  look(sessions: DeviceSession[], devices: { url: string; name: string }[], now: number, watching: boolean): { show: Notice[]; clear: string[] } {
    const show: Notice[] = []
    const waiting = new Set<string>()
    const alive = new Set<string>()
    for (const s of sessions) {
      const dev = devices.find((d) => d.url === s.device)
      if (!dev || s.ended_at) continue
      let due: { a: Agent; m: Memory } | undefined
      for (const a of s.agents) {
        if (a.state === 'ended') continue
        alive.add(a.id)
        const m = this.#remember(a, now)
        if (!m.event) continue
        waiting.add(s.id)
        // Nothing from before the app knew this device.
        if (watching || !this.#devices.has(s.device)) m.told = true
        else if (!m.told && now - m.from >= SETTLE) {
          m.told = true
          if (!due || m.kind !== 'done') due = { a, m } // a question matters more
        }
      }
      if (!due) continue
      const where = [sessionTitle(s), s.title ? s.project : '', devices.length > 1 ? dev.name : '']
      show.push({
        session: s.id,
        title: `${kindLabel[due.a.kind] ?? due.a.kind} ${SAYS[due.m.kind as Kind]}`,
        body: where.filter(Boolean).join(' · '),
      })
    }
    this.#devices = new Set(devices.map((d) => d.url))
    for (const id of this.#agents.keys()) if (!alive.has(id)) this.#agents.delete(id)

    const clear = [...this.#shown].filter((id) => watching || !waiting.has(id))
    clear.forEach((id) => this.#shown.delete(id))
    show.forEach((n) => this.#shown.add(n.session))
    return { show, clear }
  }

  #remember(a: Agent, now: number): Memory {
    let m = this.#agents.get(a.id)
    if (!m) this.#agents.set(a.id, (m = { event: '', kind: '', from: 0, told: false, turnAt: 0, worked: 0 }))
    if (a.state === 'working' || a.state === 'needs_input') {
      // The device says since when, unless its clock is ahead.
      if (!m.turnAt) m.turnAt = Math.min(now, a.updated_at * 1000)
    } else if (m.turnAt) {
      m.worked = now - m.turnAt
      m.turnAt = 0
    }
    let kind = kindOf(a)
    if (kind === 'done' && m.worked < LONG_TURN) kind = ''
    const event = kind && `${kind} ${a.updated_at}`
    if (event !== m.event) Object.assign(m, { event, kind, from: now, told: false })
    return m
  }
}
