// Global Quick Switcher (Ctrl+K) filtering & ranking across sessions, projects and actions.
import type { IconName } from './icons'

export type SwitchKind = 'action' | 'live' | 'history' | 'project'

export interface SwitchItem {
  id: string
  kind: SwitchKind
  title: string
  subtitle: string
  keywords?: string
  icon: IconName
  agentKind?: string
  badge?: string
  run: () => void
}

const KIND_ORDER: Record<SwitchKind, number> = {
  live: 0,
  action: 1,
  project: 2,
  history: 3,
}

/** Filters and ranks quick-switcher items against query tokens. */
export function filterSwitchItems(items: SwitchItem[], query: string, limit = 40): SwitchItem[] {
  const q = query.trim().toLowerCase()
  if (!q) {
    return [...items].sort((a, b) => KIND_ORDER[a.kind] - KIND_ORDER[b.kind]).slice(0, limit)
  }
  const tokens = q.split(/\s+/).filter(Boolean)
  const scored: { item: SwitchItem; score: number }[] = []
  for (const item of items) {
    const title = item.title.toLowerCase()
    const hay = `${title} ${item.subtitle.toLowerCase()} ${(item.keywords ?? '').toLowerCase()}`
    if (!tokens.every((t) => hay.includes(t))) continue
    let score = 20 + KIND_ORDER[item.kind]
    if (title === q) score = 0
    else if (title.startsWith(q)) score = 2 + KIND_ORDER[item.kind]
    else if (tokens.every((t) => title.includes(t))) score = 10 + KIND_ORDER[item.kind]
    scored.push({ item, score })
  }
  scored.sort((a, b) => a.score - b.score || a.item.title.localeCompare(b.item.title))
  return scored.slice(0, limit).map((s) => s.item)
}
