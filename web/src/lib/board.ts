import type { Card, CardStatus, Roadmap } from './types'

// The board's columns and what goes in them (DESIGN §17).

export const columns: { status: CardStatus; label: string }[] = [
  { status: 'todo', label: 'To do' },
  { status: 'doing', label: 'Doing' },
  { status: 'blocked', label: 'Blocked' },
  { status: 'review', label: 'Review' },
  { status: 'done', label: 'Done' },
]

/** Milestones to filter by: the roadmap's, in its order, then any a card names that the roadmap doesn't. */
export function milestones(cards: Card[], roadmap: Roadmap | null): string[] {
  const out = (roadmap?.milestones ?? []).map((m) => m.title)
  for (const c of cards) if (c.milestone && !out.includes(c.milestone)) out.push(c.milestone)
  return out
}

/** Cards of one column, oldest first (ids are time-sortable ULIDs). milestone '' = all. */
export function inColumn(cards: Card[], status: CardStatus, milestone = ''): Card[] {
  return cards
    .filter((c) => c.status === status && (!milestone || c.milestone === milestone))
    .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
}

/** Done and total checklist items of a milestone, for its progress bar. */
export function progress(roadmap: Roadmap | null, title: string): [number, number] {
  const items = roadmap?.milestones.find((m) => m.title === title)?.items ?? []
  return [items.filter((i) => i.done).length, items.length]
}

/** What a started card's agent is told: its title, then its notes. */
export function taskOf(c: Pick<Card, 'title' | 'body'>): string {
  return c.body.trim() ? `${c.title}\n\n${c.body.trim()}` : c.title
}
