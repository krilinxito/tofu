import type { Project } from './types'

/**
 * Where the folder picker opens: the folder holding the newest project, as a
 * path relative to `home` ('/'-separated), or '' (home) if that's outside it.
 */
export function startFolder(projects: Pick<Project, 'id' | 'root' | 'created_at'>[], home: string): string {
  const newest = projects.filter((p) => p.id !== 'scratch').sort((a, b) => b.created_at - a.created_at)[0]
  if (!newest) return ''
  const norm = (s: string) => s.replace(/\\/g, '/').replace(/\/+$/, '')
  const parent = norm(newest.root).split('/').slice(0, -1).join('/')
  const h = norm(home)
  if (parent.toLowerCase() === h.toLowerCase()) return ''
  return parent.toLowerCase().startsWith(h.toLowerCase() + '/') ? parent.slice(h.length + 1) : ''
}
