// Notifications on the phone (ADR 0014). The Tofu app registers with the
// push distributor (the ntfy app) and gives every paired daemon its endpoint
// and keys; each daemon then sends there, encrypted for this phone.
import type { Daemon } from './api'
import { phone, type PushState } from './native'

const KEY = 'tofu.push'

interface Saved {
  on: boolean
  /** The endpoint each daemon has, and the id it gave this phone. */
  given: Record<string, { id: string; endpoint: string }>
}

function load(): Saved {
  try {
    const s = JSON.parse(localStorage.getItem(KEY) ?? '')
    return { on: !!s.on, given: s.given ?? {} }
  } catch {
    return { on: false, given: {} }
  }
}

export class Push {
  on = $state(false)
  state = $state<PushState | null>(null)
  /** Why the last registration with a daemon failed, '' if none did. */
  error = $state('')
  /** Turning on, until the endpoint arrives. */
  busy = $state(false)

  #saved = load()
  #daemons: () => Daemon[]

  constructor(daemons: () => Daemon[]) {
    this.#daemons = daemons
    this.on = this.#saved.on
  }

  async start() {
    phone
      .onPush((s) => {
        const fresh = s.endpoint !== this.state?.endpoint
        this.state = s
        if (this.on && fresh && !this.busy) this.sync(true)
      })
      .catch(() => {})
    this.state = await phone.state()
    if (this.on) this.sync()
  }

  #save() {
    localStorage.setItem(KEY, JSON.stringify(this.#saved))
  }

  async enable() {
    this.on = this.#saved.on = true
    this.#save()
    this.error = ''
    this.busy = true
    this.state = await phone.enable()
    // The endpoint comes by event; ask again too, in case it is missed.
    for (let i = 0; i < 20 && this.on && !this.state.endpoint && this.state.distributors && !this.state.failed; i++) {
      await new Promise((r) => setTimeout(r, 500))
      this.state = await phone.state()
    }
    this.busy = false
    if (this.state.endpoint) await this.sync(true)
  }

  async disable() {
    this.on = this.#saved.on = false
    this.busy = false
    const given = this.#saved.given
    this.#saved.given = {}
    this.#save()
    for (const d of this.#daemons()) {
      const g = given[d.dev.url]
      if (g) await d.removePhone(g.id).catch(() => {})
    }
    this.state = await phone.disable()
  }

  /** Gives the endpoint to every daemon that doesn't have it yet. With test,
   * the phone buzzes once, from the first one. */
  async sync(test = false) {
    const s = this.state
    if (!this.on || !s?.endpoint) return
    let errors: string[] = []
    for (const d of this.#daemons()) {
      const url = d.dev.url
      if (this.#saved.given[url]?.endpoint === s.endpoint && !test) continue
      try {
        const r = await d.addPhone({ endpoint: s.endpoint, key: s.key, auth: s.auth, device: url, name: s.name, test })
        test = false
        this.#saved.given[url] = { id: r.id, endpoint: s.endpoint }
        if (r.error) errors.push(r.error)
      } catch (e) {
        errors.push(`${d.dev.name || url}: ${e instanceof Error ? e.message : e}`)
      }
    }
    this.#save()
    this.error = errors.join(' · ')
  }

  /** A device was unpaired: it stops sending here. */
  async forget(d: Daemon) {
    const g = this.#saved.given[d.dev.url]
    if (!g) return
    delete this.#saved.given[d.dev.url]
    this.#save()
    await d.removePhone(g.id).catch(() => {})
  }
}
