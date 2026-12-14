// Text files in and out of the editor without changing a byte the user
// didn't touch (DESIGN §16).

export interface TextFile {
  text: string
  eol: '\n' | '\r\n'
  /** Why it can only be read, '' if it can be edited. */
  readonly: string
}

export function decodeText(b: Uint8Array): TextFile {
  let text: string
  let readonly = ''
  try {
    // ignoreBOM keeps a byte order mark in the text, so saving keeps it too.
    text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(b)
  } catch {
    text = new TextDecoder('windows-1252').decode(b)
    readonly = 'This file isn’t UTF-8, so it can only be read.'
  }
  // With mixed line endings the editor breaks lines at \n only, and leaves
  // each \r where it is.
  const all = (text.match(/\n/g) ?? []).length
  const crlf = (text.match(/\r\n/g) ?? []).length
  return { text, eol: all > 0 && all === crlf ? '\r\n' : '\n', readonly }
}

/** Unsaved text, kept while the app is open: leaving a file, or the whole
 *  view, never loses what was typed. */
export interface Draft {
  text: string
  etag: string // the version it started from
}

const drafts = new Map<string, Draft>()
const key = (device: string, project: string, path: string) => JSON.stringify([device, project, path])

export const draft = {
  get: (device: string, project: string, path: string) => drafts.get(key(device, project, path)),
  set: (device: string, project: string, path: string, d: Draft) => void drafts.set(key(device, project, path), d),
  drop: (device: string, project: string, path: string) => void drafts.delete(key(device, project, path)),
}

if (typeof window !== 'undefined') {
  window.addEventListener('beforeunload', (e) => {
    if (drafts.size) e.preventDefault()
  })
}

/** A path written in a file, as a path in the project; '' if it isn't one. */
export function projectPath(from: string, ref: string): string {
  if (/^[a-z][a-z0-9+.-]*:|^\/\/|^#/i.test(ref)) return ''
  let clean = ref.replace(/[?#].*$/, '')
  try {
    clean = decodeURIComponent(clean)
  } catch {
    /* a stray %: take it as it is */
  }
  if (!clean) return ''
  const out = clean.startsWith('/') ? [] : from.split('/').slice(0, -1)
  for (const s of clean.split('/')) {
    if (s === '..') {
      if (!out.length) return ''
      out.pop()
    } else if (s && s !== '.') out.push(s)
  }
  return out.join('/')
}
