// Per-agent client-side message queue (ADR 0031): messages the user wrote while
// an agent was busy, sent in order as soon as the agent returns to idle.
// Pauses auto-drain on send failure so failed sends never spin in an infinite retry loop.

export interface QueuedMessage {
  id: number
  text: string
  at: number
}

let nextId = 1

export class MessageQueue {
  #items = new Map<string, QueuedMessage[]>()
  #paused = new Map<string, string>()
  #listeners = new Set<() => void>()

  subscribe(fn: () => void): () => void {
    this.#listeners.add(fn)
    return () => this.#listeners.delete(fn)
  }

  #emit() {
    for (const fn of this.#listeners) fn()
  }

  list(agentId: string): QueuedMessage[] {
    return this.#items.get(agentId) ?? []
  }

  pausedError(agentId: string): string {
    return this.#paused.get(agentId) ?? ''
  }

  pause(agentId: string, reason: string) {
    this.#paused.set(agentId, reason || 'Send failed — tap retry when ready')
    this.#emit()
  }

  resume(agentId: string) {
    if (!this.#paused.has(agentId)) return
    this.#paused.delete(agentId)
    this.#emit()
  }

  enqueue(agentId: string, text: string): QueuedMessage | null {
    const body = text.trim()
    if (!body) return null
    const msg: QueuedMessage = { id: nextId++, text: body, at: Date.now() }
    const cur = this.#items.get(agentId) ?? []
    this.#items.set(agentId, [...cur, msg])
    this.#paused.delete(agentId)
    this.#emit()
    return msg
  }

  /** Puts a message back at the front of the queue (preserving original order). */
  unshift(agentId: string, msg: QueuedMessage) {
    const cur = this.#items.get(agentId) ?? []
    this.#items.set(agentId, [msg, ...cur])
    this.#emit()
  }

  shift(agentId: string): QueuedMessage | undefined {
    const cur = this.#items.get(agentId)
    if (!cur?.length) return undefined
    const [first, ...rest] = cur
    if (rest.length) this.#items.set(agentId, rest)
    else this.#items.delete(agentId)
    this.#emit()
    return first
  }

  remove(agentId: string, id: number): QueuedMessage | undefined {
    const cur = this.#items.get(agentId)
    if (!cur?.length) return undefined
    const found = cur.find((x) => x.id === id)
    if (!found) return undefined
    const rest = cur.filter((x) => x.id !== id)
    if (rest.length) this.#items.set(agentId, rest)
    else {
      this.#items.delete(agentId)
      this.#paused.delete(agentId)
    }
    this.#emit()
    return found
  }

  clear(agentId: string) {
    if (!this.#items.has(agentId) && !this.#paused.has(agentId)) return
    this.#items.delete(agentId)
    this.#paused.delete(agentId)
    this.#emit()
  }
}

export const messageQueue = new MessageQueue()
