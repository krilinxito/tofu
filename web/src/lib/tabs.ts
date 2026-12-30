// Agent tabs of a session (DESIGN §13.1): which one is shown, remembered per
// session on this device, and the keys that switch between them.

const KEY = 'tofu.tabs'
const MAX = 200 // sessions remembered; the oldest choices are dropped

type Store = Pick<Storage, 'getItem' | 'setItem'>

function load(store: Store): Record<string, string> {
  try {
    const o = JSON.parse(store.getItem(KEY) ?? '{}')
    if (!o || typeof o !== 'object' || Array.isArray(o)) return {}
    return Object.fromEntries(Object.entries(o).filter(([, v]) => typeof v === 'string')) as Record<string, string>
  } catch {
    return {}
  }
}

const slot = (device: string, session: string) => `${device}/${session}`

/** The agent last shown in a session, '' if none. */
export function recall(device: string, session: string, store: Store = localStorage): string {
  return load(store)[slot(device, session)] ?? ''
}

/** Remembers the agent shown in a session. */
export function remember(device: string, session: string, agent: string, store: Store = localStorage) {
  const all = load(store)
  const k = slot(device, session)
  if (all[k] === agent) return
  delete all[k] // re-added last, so it is the newest
  all[k] = agent
  const keys = Object.keys(all)
  for (const old of keys.slice(0, Math.max(0, keys.length - MAX))) delete all[old]
  try {
    store.setItem(KEY, JSON.stringify(all))
  } catch {
    // storage full or refused: the choice lasts until the page reloads
  }
}

/** The tab to show: the one the user chose last if it is there, else the
 * current one, else the first. '' when there are no tabs. */
export function pick(ids: string[], current: string, remembered: string): string {
  if (ids.includes(remembered)) return remembered
  if (ids.includes(current)) return current
  return ids[0] ?? ''
}

/** The tab `step` places away from `current`, wrapping around. */
export function step(ids: string[], current: string, by: number): string {
  if (!ids.length) return ''
  const i = Math.max(0, ids.indexOf(current))
  return ids[(((i + by) % ids.length) + ids.length) % ids.length]
}

type Keys = Pick<KeyboardEvent, 'key' | 'code' | 'altKey' | 'ctrlKey' | 'metaKey' | 'shiftKey'>

/** What a key press asks of the tabs: Alt+1…9 picks a tab (9 = the last),
 * Ctrl+Tab and Ctrl+Shift+Tab go to the next and previous one. Browsers keep
 * Ctrl+Tab for themselves; the desktop app gets it. */
export function tabKey(e: Keys): { to: number } | { by: number } | null {
  if (e.key === 'Tab' && e.ctrlKey && !e.altKey && !e.metaKey) return { by: e.shiftKey ? -1 : 1 }
  if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
    // code, not key: Alt+digit types other characters on some layouts
    const m = /^Digit([1-9])$/.exec(e.code)
    if (m) return { to: Number(m[1]) === 9 ? -1 : Number(m[1]) - 1 }
  }
  return null
}

/** The tab a key press goes to, or '' if it isn't one for the tabs. */
export function target(ids: string[], current: string, e: Keys): string {
  const k = tabKey(e)
  if (!k || !ids.length) return ''
  if ('by' in k) return step(ids, current, k.by)
  return k.to === -1 ? ids[ids.length - 1] : (ids[k.to] ?? '')
}
