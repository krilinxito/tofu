import type { Daemon } from './api'
import type { DeviceSession } from './sessions'
import type { Session } from './types'

/** A message on a daemon's /events stream (DESIGN §11.2). */
export interface DaemonEvent {
  type: string
  session?: Session
  id?: string
  sessions?: Session[]
  project?: string // file.changed
  path?: string
}

/** Files and folders on screen, whose changes the device should report. */
export interface Watch {
  project: string
  paths: string[]
}

/** Returns a device's sessions after an event. Unknown events change nothing. */
export function applyEvent(xs: DeviceSession[], e: DaemonEvent, device: string): DeviceSession[] {
  if (e.type === 'snapshot') return (e.sessions ?? []).map((s) => ({ ...s, device }))
  if (e.type === 'session.deleted') return xs.filter((s) => s.id !== e.id)
  if (!e.type.startsWith('session.') || !e.session) return xs
  const next = { ...e.session, device }
  return xs.some((s) => s.id === next.id) ? xs.map((s) => (s.id === next.id ? next : s)) : [...xs, next]
}

const RETRY_MIN = 1000
const RETRY_MAX = 30_000

/** Keeps a connection to /events open, reconnecting until stopped. */
export class EventStream {
  #ws: WebSocket | null = null
  #timer = 0
  #delay = RETRY_MIN
  #stopped = false
  #watch: Watch | null = null

  constructor(
    private api: Daemon,
    private on: { event: (e: DaemonEvent) => void; down: () => void },
  ) {
    this.#open()
  }

  #open() {
    clearTimeout(this.#timer)
    const ws = new WebSocket(this.api.wsURL('/events'), this.api.wsProtocols())
    this.#ws = ws
    ws.onopen = () => ws === this.#ws && this.#sendWatch()
    ws.onmessage = (m) => {
      if (ws !== this.#ws) return
      this.#delay = RETRY_MIN
      try {
        this.on.event(JSON.parse(m.data))
      } catch {
        /* not JSON: ignore */
      }
    }
    ws.onclose = () => {
      if (ws !== this.#ws) return // replaced by restart()
      this.#ws = null
      this.on.down()
      if (this.#stopped) return
      this.#timer = window.setTimeout(() => this.#open(), this.#delay)
      this.#delay = Math.min(this.#delay * 2, RETRY_MAX)
    }
  }

  /** Tells the device that the user is using Tofu. */
  active() {
    this.#send({ type: 'active' })
  }

  /** Asks for `file.changed` events about these paths, and no others. */
  watch(w: Watch | null) {
    this.#watch = w
    this.#sendWatch()
  }

  #sendWatch() {
    this.#send({ type: 'watch', ...(this.#watch ?? { project: '', paths: [] }) })
  }

  #send(m: unknown) {
    if (this.#ws?.readyState === WebSocket.OPEN) this.#ws.send(JSON.stringify(m))
  }

  restart() {
    if (this.#stopped) return
    const old = this.#ws
    this.#ws = null
    old?.close()
    this.on.down()
    this.#delay = RETRY_MIN
    this.#open()
  }

  stop() {
    this.#stopped = true
    clearTimeout(this.#timer)
    const old = this.#ws
    this.#ws = null
    old?.close()
  }
}
