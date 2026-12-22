// Per-agent client-side message queue (ADR 0031): messages the user wrote while
// an agent was busy, sent in order as soon as the agent returns to idle.

export interface QueuedMessage {
  id: number
  text: string
  at: number
}

let nextId = 1

export class MessageQueue {
  #items = new Map<string, QueuedMessage[]>()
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

  enqueue(agentId: string, text: string): QueuedMessage | null {
    const body = text.trim()
    if (!body) return null
    const msg: QueuedMessage = { id: nextId++, text: body, at: Date.now() }
    const cur = this.#items.get(agentId) ?? []
    this.#items.set(agentId, [...cur, msg])
    this.#emit()
    return msg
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
    else this.#items.delete(agentId)
    this.#emit()
    return found
  }

  clear(agentId: string) {
    if (!this.#items.has(agentId)) return
    this.#items.delete(agentId)
    this.#emit()
  }
}

export const messageQueue = new MessageQueue()
