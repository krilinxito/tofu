// Hash routes, so the phone's back button and deep links work. The pairing
// fragment (#pair=…) is read and removed before routing starts.
//   #/s/<device origin>/<session id>   #/p[/<device>[/<project>]]   #/settings   #/usage

export type Route =
  | { name: 'home' }
  | { name: 'session'; device: string; id: string }
  | { name: 'projects'; device?: string; project?: string }
  | { name: 'settings' }
  | { name: 'usage' }

const enc = encodeURIComponent

export function toHash(r: Route): string {
  switch (r.name) {
    case 'session':
      return `#/s/${enc(r.device)}/${enc(r.id)}`
    case 'projects':
      return '#/p' + (r.device ? `/${enc(r.device)}` + (r.project ? `/${enc(r.project)}` : '') : '')
    case 'settings':
      return '#/settings'
    case 'usage':
      return '#/usage'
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
  if (d[0] === 's' && d.length === 3) return { name: 'session', device: d[1], id: d[2] }
  if (d[0] === 'p' && d.length <= 3) return { name: 'projects', device: d[1], project: d[2] }
  if (d[0] === 'settings') return { name: 'settings' }
  if (d[0] === 'usage') return { name: 'usage' }
  return { name: 'home' }
}
