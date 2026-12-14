import type { NotifySettings } from './types'

/** Opens the ntfy app on Android, already subscribed to the topic. */
export function subscribeLink(n: Pick<NotifySettings, 'url' | 'topic'>): string {
  const u = new URL(n.url)
  const q = new URLSearchParams({ display: 'Tofu' })
  if (u.protocol === 'http:') q.set('secure', 'false')
  return `ntfy://${u.host}/${n.topic}?${q}`
}

const EVERY = 20_000

/** Calls `tell` when the user does something, at most every 20 s, so their
 *  phone stays quiet while they are using Tofu (DESIGN §14). */
export function watchActivity(target: EventTarget, tell: () => void, now = Date.now): () => void {
  let last = -Infinity
  const on = () => {
    if (now() - last < EVERY) return
    last = now()
    tell()
  }
  const types = ['pointerdown', 'pointermove', 'wheel', 'keydown']
  // Capturing: the terminal keeps its key events to itself.
  for (const t of types) target.addEventListener(t, on, { capture: true, passive: true })
  return () => types.forEach((t) => target.removeEventListener(t, on, { capture: true }))
}
