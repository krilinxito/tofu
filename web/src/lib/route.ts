// Hash routes, so the phone's back button and deep links work. The pairing
// fragment (#pair=…) is read and removed before routing starts.
//   #/s/<device origin>/<session id>   #/p[/<device>[/<project>[/files|/board]]]   #/settings   #/usage   #/extensions

export type Route =
  | { name: 'home' }
  | { name: 'studio' }
  | { name: 'session'; device: string; id: string }
  | { name: 'projects'; device?: string; project?: string; tab?: ProjectTab }
  | { name: 'inbox' }
  | { name: 'automation' }
  | { name: 'settings' }
  | { name: 'usage' }
  | { name: 'extensions' }
  | { name: 'guide' }

/** A project's page: its sessions (the default), its files, git diff or its board. */
export type ProjectTab = 'files' | 'diff' | 'board'

const enc = encodeURIComponent

export function toHash(r: Route): string {
  switch (r.name) {
    case 'studio':
      return '#/studio'
    case 'session':
      return `#/s/${enc(r.device)}/${enc(r.id)}`
    case 'projects':
      return '#/p' + (r.device ? `/${enc(r.device)}` + (r.project ? `/${enc(r.project)}` + (r.tab ? `/${r.tab}` : '') : '') : '')
    case 'inbox':
      return '#/inbox'
    case 'automation':
      return '#/automation'
    case 'settings':
      return '#/settings'
    case 'usage':
      return '#/usage'
    case 'extensions':
      return '#/extensions'
    case 'guide':
      return '#/guide'
    default:
      return ''
  }
}

export function fromHash(hash: string): Route {
  const parts = hash.replace(/^#\/?/, '').split('/').filter(Boolean)
  let d: string[]
  try {
    d = parts.map(decodeURIComponent)
  } catch {
    return { name: 'home' }
  }
  if (d[0] === 'studio') return { name: 'studio' }
  if (d[0] === 's' && d.length === 3) return { name: 'session', device: d[1], id: d[2] }
  if (d[0] === 'p' && d.length <= 3) return { name: 'projects', device: d[1], project: d[2] }
  if (d[0] === 'p' && d.length === 4 && (d[3] === 'files' || d[3] === 'diff' || d[3] === 'board')) return { name: 'projects', device: d[1], project: d[2], tab: d[3] }
  if (d[0] === 'inbox') return { name: 'inbox' }
  if (d[0] === 'automation') return { name: 'automation' }
  if (d[0] === 'settings') return { name: 'settings' }
  if (d[0] === 'usage') return { name: 'usage' }
  if (d[0] === 'extensions') return { name: 'extensions' }
  if (d[0] === 'guide') return { name: 'guide' }
  return { name: 'home' }
}
