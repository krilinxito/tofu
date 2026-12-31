import { ApiError, type Daemon } from './api'
import { append, emptyFeed, prepend, sameMessage, type Feed, type Shot } from './conversation'
import { splitSystemPrompt } from './promptFold'
import type { Progress } from './types'

const WAIT = 25 // seconds a request waits for something new
// Browsers allow six connections per HTTP/1.1 address, shared by its tabs.
// With several readers on screen they ask again instead of holding one each.
const MAX_HELD = 2
let running = 0

const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((done) => {
    const t = setTimeout(done, ms)
    signal.addEventListener('abort', () => (clearTimeout(t), done()), { once: true })
  })

/** Follows one agent's (or subagent's) conversation. */
export class Conversation {
  feed = $state.raw<Feed>(emptyFeed)
  status = $state<'loading' | 'live' | 'offline' | 'failed'>('loading')
  error = $state('')
  loadingOlder = $state(false)
  /** Sent, but not in the conversation yet. */
  pending = $state<{ id: number; text: string }[]>([])

  progress = $state.raw<Progress>({})

  #ctl: AbortController | null = null
  #images = new Map<string, Promise<string>>() // object URLs
  #n = 0

  constructor(
    private api: Daemon,
    private session: string,
    private agent: string,
    private sub: string | undefined,
    private past?: string, // an earlier conversation, by id
  ) {}

  /** Reads what's new until stopped; with `follow` false, just once. */
  start(follow = true) {
    this.stop()
    const ctl = new AbortController()
    this.#ctl = ctl
    this.#run(ctl.signal, follow)
  }

  stop() {
    this.#ctl?.abort()
    this.#ctl = null
  }

  async #run(signal: AbortSignal, follow: boolean) {
    running++
    let delay = 500
    let first = true // what we already know, without waiting
    while (!signal.aborted) {
      const hold = running <= MAX_HELD
      try {
        const loaded = this.status !== 'loading'
        const p = await this.api.transcript(
          this.session,
          this.agent,
          {
            sub: this.sub,
            past: this.past,
            conversation: this.feed.conversation,
            after: loaded ? this.feed.end : undefined,
            wait: first || !hold ? undefined : WAIT,
          },
          signal,
        )
        if (signal.aborted) break
        const before = this.feed
        this.feed = append(before, p)
        if (p.progress || this.feed.conversation !== before.conversation) this.progress = p.progress ?? {}
        this.#settle(before)
        this.status = 'live'
        this.error = ''
        delay = 500
        // Long conversations arrive in several pages.
        if (first && loaded && p.items.length) continue
        first = false
        if (!follow) break
        if (!hold) await sleep(1000, signal)
      } catch (e) {
        if (signal.aborted) break
        if (e instanceof ApiError && e.status < 500) {
          this.status = 'failed'
          this.error = e.status === 404 ? 'This conversation is gone' : e.message
          break
        }
        this.status = this.status === 'loading' ? 'loading' : 'offline'
        first = true
        await sleep(delay, signal)
        delay = Math.min(delay * 2, 8000)
      }
    }
    running--
  }

  get more(): boolean {
    return this.feed.start > 0
  }

  async older() {
    if (this.loadingOlder || !this.more) return
    this.loadingOlder = true
    try {
      const { conversation, start } = this.feed
      const p = await this.api.transcript(this.session, this.agent, { sub: this.sub, past: this.past, conversation, before: start })
      if (this.feed.conversation === conversation) this.feed = prepend(this.feed, p)
    } catch {
      /* scrolling up again retries */
    } finally {
      this.loadingOlder = false
    }
  }

  /** An address for an image of the conversation, good until `dispose`.
   *  <img> can't send the token, so it's fetched here. */
  image(s: Shot): Promise<string> {
    const { conversation } = this.feed
    const key = `${conversation}/${s.item}/${s.n}`
    let url = this.#images.get(key)
    if (!url) {
      url = this.api.image(this.session, this.agent, { sub: this.sub, conversation, item: s.item, n: s.n }).then((b) => URL.createObjectURL(b))
      url.catch(() => this.#images.delete(key)) // asking again retries
      this.#images.set(key, url)
    }
    return url
  }

  dispose() {
    this.stop()
    for (const url of this.#images.values()) url.then(URL.revokeObjectURL, () => {})
    this.#images.clear()
  }

  /** Shows a message at once and sends it when the agent is ready. */
  async send(text: string, ready: () => Promise<void>) {
    const id = ++this.#n
    this.pending.push({ id, text })
    try {
      await ready()
      await this.api.send(this.session, this.agent, text)
    } catch (e) {
      this.drop(id)
      throw e
    }
    return id
  }

  drop(id: number) {
    this.pending = this.pending.filter((p) => p.id !== id)
  }

  /** Forgets pending messages that have arrived. */
  #settle(before: Feed) {
    if (!this.pending.length) return
    if (this.feed.conversation !== before.conversation && before.conversation) {
      this.pending = [] // /clear and the like
      return
    }
    const said = this.feed.items.slice(before.conversation ? before.items.length : 0).filter((i) => i.kind === 'user')
    for (const s of said) {
      // An agent whose context was cleared gets its role before the message.
      const said = [s.text ?? '', splitSystemPrompt(s.text ?? '').userBody]
      const i = this.pending.findIndex((p) => said.some((t) => sameMessage(p.text, t)))
      if (i >= 0) this.pending.splice(i, 1)
    }
  }
}

/** Holds one active Conversation keyed strictly by (api, session, agentId, subId)
 *  so SSE `session.updated` replacements of the Agent/Subagent object never
 *  recreate the feed, lose scroll/older() history, or unmount <Viewer>. */
export class ConversationSlot {
  #api?: Daemon
  #session = ''
  #agentId = ''
  #subId?: string
  #past?: string
  #conv?: Conversation

  get(api: Daemon, session: string, agentId: string, subId?: string, past?: string): Conversation {
    if (this.#conv && this.#api === api && this.#session === session && this.#agentId === agentId && this.#subId === subId && this.#past === past) {
      return this.#conv
    }
    this.#conv?.dispose()
    this.#api = api
    this.#session = session
    this.#agentId = agentId
    this.#subId = subId
    this.#past = past
    this.#conv = new Conversation(api, session, agentId, subId, past)
    return this.#conv
  }

  dispose() {
    this.#conv?.dispose()
    this.#conv = undefined
  }
}

/** What the user was writing, kept while they look elsewhere. */
export const drafts = new Map<string, string>()
