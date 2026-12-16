import type { DeviceSession } from './sessions'

// A computer that is off, asleep or off the network can't be told anything:
// its agents keep running if it is only off the network, and can't be
// stopped from here until it answers again (DESIGN §13.3). The user can ask
// this client to end a session once its computer is back; the wish is kept
// here, on this client, not on the computer.

export interface PendingEnd {
  device: string // the paired device's url
  id: string // the session
  at: number // when the user asked, unix ms
}

const KEY = 'tofu.endWhenBack'
const MAX_AGE = 7 * 24 * 3600_000 // a wish older than a week is dropped

export function loadPending(store: Pick<Storage, 'getItem'> = localStorage, now = Date.now()): PendingEnd[] {
  try {
    const xs = JSON.parse(store.getItem(KEY) ?? '[]')
    if (!Array.isArray(xs)) return []
    return xs.filter(
      (x): x is PendingEnd =>
        typeof x?.device === 'string' && typeof x?.id === 'string' && typeof x?.at === 'number' && now - x.at < MAX_AGE,
    )
  } catch {
    return []
  }
}

export function savePending(xs: PendingEnd[], store: Pick<Storage, 'setItem'> = localStorage) {
  store.setItem(KEY, JSON.stringify(xs))
}

export const isPending = (xs: PendingEnd[], device: string, id: string) => xs.some((x) => x.device === device && x.id === id)

/** What to do with the wishes for a device that answers again, given the
 *  sessions it reports: end the ones still live, forget the rest (ended or
 *  gone meanwhile). */
export function dueEnds(xs: PendingEnd[], device: string, sessions: DeviceSession[]): { end: string[]; drop: string[] } {
  const end: string[] = []
  const drop: string[] = []
  for (const x of xs) {
    if (x.device !== device) continue
    const s = sessions.find((y) => y.id === x.id)
    if (s && !s.ended_at) end.push(x.id)
    else drop.push(x.id)
  }
  return { end, drop }
}
