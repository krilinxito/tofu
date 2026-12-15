import { ApiError, type Paired } from './api'

// Pairing (DESIGN §12 S4, ADR 0019). A link looks like
//   https://pc.tail1234.ts.net/#code=<32 hex>&name=pc
// The code works once, for five minutes: this device redeems it for a token
// of its own. It sits in the fragment, which browsers never send to a server.
// Links from before 0.14 carry `#pair=<64 hex>`, a computer's own token,
// which works only on that computer.

const TOKEN = /^[0-9a-f]{64}$/
const CODE = /^[0-9a-f]{32}$/

export interface PairFragment {
  token?: string
  code?: string
  name: string
}

/** A pairing link, read: a code to redeem or (old links) a token. */
export interface Invite extends PairFragment {
  url: string
}

/** Reads `#code=…&name=…` (or the older `#pair=…` and `#token=…`). */
export function parseFragment(hash: string): PairFragment | null {
  const q = new URLSearchParams(hash.replace(/^#/, ''))
  const name = (q.get('name') ?? '').trim()
  const code = (q.get('code') ?? '').trim().toLowerCase()
  if (CODE.test(code)) return { code, name }
  const token = (q.get('pair') ?? q.get('token') ?? '').trim().toLowerCase()
  if (TOKEN.test(token)) return { token, name }
  return null
}

/** Parses a full pairing link pasted by the user. */
export function parseLink(link: string): Invite | null {
  let u: URL
  try {
    u = new URL(link.trim())
  } catch {
    return null
  }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') return null
  const f = parseFragment(u.hash)
  if (!f) return null
  return { ...f, url: u.origin, name: f.name || u.hostname.split('.')[0] }
}

/** The link that pairs another device with the computer at `publicURL`. */
export function pairLink(publicURL: string, code: string, name: string): string {
  const q = new URLSearchParams({ code })
  if (name) q.set('name', name)
  return `${publicURL.replace(/\/$/, '')}/#${q}`
}

/** How this device is named in a computer's list of paired devices. */
export function deviceLabel(ua: string, app: 'phone' | 'desktop' | 'browser'): string {
  const os = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Windows/.test(ua) ? 'Windows' : /Mac OS X/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : ''
  if (app === 'phone') {
    const model = /Android [\d.]+; ([^;)]+?)(?: Build\/[^;)]*)?[;)]/.exec(ua)?.[1]?.trim()
    return model && model !== 'K' ? `Tofu on ${model}` : 'Tofu on a phone'
  }
  if (app === 'desktop') return os ? `Tofu app on ${os}` : 'Tofu app'
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : 'Browser'
  return os ? `${browser} on ${os}` : browser
}

/** What to tell the user when pairing fails. */
export function pairError(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.code === 'bad_code') return 'That code was used or has expired. Make a new one on the computer.'
    if (e.code === 'too_many') return 'Too many wrong codes. Wait a minute and try again.'
    if (e.status === 403) return 'That computer only pairs devices of its owner’s Tailscale account.'
    return e.message
  }
  if (e instanceof TypeError) return 'Can’t reach that computer. Is Tailscale on, on both devices?'
  return e instanceof Error ? e.message : String(e)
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
