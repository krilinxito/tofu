import type { Paired } from './api'

// Pairing (DESIGN §12 S4). A link looks like
//   https://pc.tail1234.ts.net/#pair=<64 hex>&name=pc
// The token sits in the fragment, which browsers never send to a server.

const TOKEN = /^[0-9a-f]{64}$/

export interface PairFragment {
  token: string
  name: string
}

/** Reads `#pair=…&name=…` (or the Phase 1 `#token=…`). */
export function parseFragment(hash: string): PairFragment | null {
  const q = new URLSearchParams(hash.replace(/^#/, ''))
  const token = (q.get('pair') ?? q.get('token') ?? '').trim().toLowerCase()
  if (!TOKEN.test(token)) return null
  return { token, name: (q.get('name') ?? '').trim() }
}

/** Parses a full pairing link pasted by the user. */
export function parseLink(link: string): Paired | null {
  let u: URL
  try {
    u = new URL(link.trim())
  } catch {
    return null
  }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') return null
  const f = parseFragment(u.hash)
  if (!f) return null
  return { url: u.origin, token: f.token, name: f.name || u.hostname.split('.')[0] }
}

/** The link that pairs another device with `d`, reachable at `publicURL`. */
export function pairLink(publicURL: string, d: Paired): string {
  const q = new URLSearchParams({ pair: d.token })
  if (d.name) q.set('name', d.name)
  return `${publicURL.replace(/\/$/, '')}/#${q}`
}

/** Adds or replaces (by origin) a paired device; returns a new list. */
export function upsert(list: Paired[], d: Paired): Paired[] {
  const i = list.findIndex((x) => x.url === d.url)
  if (i < 0) return [...list, d]
  const out = list.slice()
  out[i] = { ...d, name: d.name || list[i].name }
  return out
}

/** Where browsers and the desktop app keep the paired devices. The Android
 * app kept them here before 0.13; now it only moves them out (lock.ts). */
export const KEY = 'tofu.devices'

/** The paired devices in `json`; bad entries are dropped. */
export function parsePaired(json: string | null): Paired[] {
  try {
    const v = JSON.parse(json ?? '[]')
    return Array.isArray(v)
      ? v.filter((d) => d && typeof d.url === 'string' && TOKEN.test(d.token)).map((d) => ({ url: d.url, token: d.token, name: String(d.name ?? '') }))
      : []
  } catch {
    return []
  }
}

export function loadPaired(storage: Storage = localStorage): Paired[] {
  return parsePaired(storage.getItem(KEY))
}

export function savePaired(list: Paired[], storage: Storage = localStorage) {
  storage.setItem(KEY, JSON.stringify(list))
}
