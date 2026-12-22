import type { Item, Progress, Tool, TranscriptPage } from './types'

// How a conversation's items become what the reader view shows (DESIGN §9.6).

export interface Feed {
  conversation: string
  items: Item[]
  start: number // offset of the oldest item loaded; 0 = all of it
  end: number // where to go on reading
}

export const emptyFeed: Feed = { conversation: '', items: [], start: 0, end: 0 }

/** Adds a page read forwards (the newest one, or what came after `end`). */
export function append(f: Feed, p: TranscriptPage): Feed {
  if (!p.conversation) return f.conversation ? emptyFeed : f
  if (p.reset || p.conversation !== f.conversation)
    return { conversation: p.conversation, items: p.items, start: p.start, end: p.end }
  if (!p.items.length) return { ...f, end: p.end }
  return { ...f, items: [...f.items, ...p.items], end: p.end }
}

/** Adds the page before the oldest item. */
export function prepend(f: Feed, p: TranscriptPage): Feed {
  if (p.reset || p.conversation !== f.conversation) return append(f, { ...p, reset: true })
  if (p.start >= f.start) return f // already there
  return { ...f, items: [...p.items, ...f.items], start: p.start }
}

/** A tool call and what came back, with the thoughts around it. Thoughts
 *  that led to no call are a step of their own. */
export interface Step {
  item: Item
  result?: Item
  before?: Item[]
  after?: Item[]
}

export type Block =
  | { type: 'user' | 'text' | 'note' | 'plan'; key: string; item: Item }
  | { type: 'work'; key: string; steps: Step[] }

/** An image of the conversation: the n-th of an item. */
export interface Shot {
  item: string
  n: number
  title: string
}

export const shots = (item: Item | undefined, title = ''): Shot[] =>
  Array.from({ length: item?.images ?? 0 }, (_, n) => ({ item: item!.id, n, title }))

/** The images the agent looked at or made in these steps. */
export const stepShots = (steps: Step[]): Shot[] => steps.flatMap((s) => shots(s.result, stepTitle(s)))

/** Joins calls with their results and groups what happens between messages. */
export function blocks(items: Item[]): Block[] {
  const results = new Map<string, Item>()
  for (const it of items) if (it.kind === 'result' && it.ref) results.set(it.ref, it)
  const out: Block[] = []
  for (const item of items) {
    // Its list of steps has a place of its own (Progress), and loading its
    // own tools is of no interest.
    if (item.kind === 'result' || item.tool?.kind === 'steps' || item.tool?.kind === 'internal') continue
    if (item.kind === 'user' || item.kind === 'text' || item.kind === 'note') {
      out.push({ type: item.kind, key: item.id, item })
    } else if (item.tool?.kind === 'plan' && item.tool.detail) {
      out.push({ type: 'plan', key: item.id, item })
    } else if (item.tool || item.kind === 'thinking') {
      const step: Step = { item, result: item.ref ? results.get(item.ref) : undefined }
      const last = out[out.length - 1]
      if (last?.type === 'work') last.steps.push(step)
      else out.push({ type: 'work', key: item.id, steps: [step] })
    }
  }
  for (const b of out) if (b.type === 'work') b.steps = foldThoughts(b.steps)
  return out
}

function foldThoughts(steps: Step[]): Step[] {
  const out: Step[] = []
  let thoughts: Item[] = []
  for (const s of steps) {
    if (!s.item.tool) thoughts.push(s.item)
    else {
      out.push(thoughts.length ? { ...s, before: thoughts } : s)
      thoughts = []
    }
  }
  if (!thoughts.length) return out
  if (!out.length) return thoughts.map((item) => ({ item }))
  out.push({ ...out.pop()!, after: thoughts })
  return out
}

const many = (n: number, one: string, more: string) => (n === 1 ? one : more.replace('#', String(n)))

/** "Read 5 files, ran 3 commands". */
export function summary(steps: Step[]): string {
  const n: Record<string, number> = {}
  for (const s of steps) {
    const k = s.item.tool?.kind ?? ''
    const group = k === 'write' ? 'edit' : ['run', 'read', 'edit', 'search', 'web', 'agent'].includes(k) ? k : k ? 'other' : 'thought'
    n[group] = (n[group] ?? 0) + 1
  }
  const parts = [
    n.read && many(n.read, 'read a file', 'read # files'),
    n.search && many(n.search, 'searched', 'searched # times'),
    n.edit && many(n.edit, 'made an edit', 'made # edits'),
    n.run && many(n.run, 'ran a command', 'ran # commands'),
    n.web && many(n.web, 'looked online', 'looked online # times'),
    n.agent && many(n.agent, 'started a subagent', 'started # subagents'),
    n.other && many(n.other, 'used a tool', 'used # tools'),
  ].filter(Boolean) as string[]
  const text = parts.length ? parts.join(', ') : 'thought'
  return text[0].toUpperCase() + text.slice(1)
}

/** Unique file paths edited or written in a work block (for turn-diff pills). */
export function editedFiles(steps: Step[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const s of steps) {
    const t = s.item.tool
    if (!t || (t.kind !== 'edit' && t.kind !== 'write') || !t.title) continue
    const clean = t.title.replace(/\\/g, '/').trim()
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    out.push(clean)
  }
  return out
}

/** One line for a call. */
export function stepTitle(s: Step): string {
  const t = s.item.tool
  if (!t) return 'Thinking'
  return t.title || t.questions?.[0]?.text || t.name
}

/** The step to show when there's room for only one. */
export function nowDoing(p: Progress): { text: string; done: number; total: number } {
  const steps = p.steps ?? []
  const done = steps.filter((s) => s.state === 'completed').length
  const s = steps.find((s) => s.state === 'in_progress') ?? steps.find((s) => s.state !== 'completed')
  return { text: s?.title ?? (steps.length ? 'All done' : ''), done, total: steps.length }
}

export interface DiffLine {
  op: ' ' | '-' | '+'
  text: string
}

const MAX_CELLS = 250_000 // lines × lines; above it, no line matching

/** A line diff of one replacement. */
export function diff(before: string, after: string): DiffLine[] {
  const a = before === '' ? [] : before.replace(/\r/g, '').replace(/\n$/, '').split('\n')
  const b = after === '' ? [] : after.replace(/\r/g, '').replace(/\n$/, '').split('\n')
  let s = 0
  while (s < a.length && s < b.length && a[s] === b[s]) s++
  let e = 0
  while (e < a.length - s && e < b.length - s && a[a.length - 1 - e] === b[b.length - 1 - e]) e++
  const x = a.slice(s, a.length - e)
  const y = b.slice(s, b.length - e)
  const same = (text: string): DiffLine => ({ op: ' ', text })
  return [...a.slice(0, s).map(same), ...middle(x, y), ...a.slice(a.length - e).map(same)]
}

function middle(a: string[], b: string[]): DiffLine[] {
  const del = (text: string): DiffLine => ({ op: '-', text })
  const add = (text: string): DiffLine => ({ op: '+', text })
  if (a.length * b.length > MAX_CELLS) return [...a.map(del), ...b.map(add)]
  // Longest common subsequence, from the end.
  const w = b.length + 1
  const len = new Uint32Array((a.length + 1) * w)
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      len[i * w + j] = a[i] === b[j] ? len[(i + 1) * w + j + 1] + 1 : Math.max(len[(i + 1) * w + j], len[i * w + j + 1])
  const out: DiffLine[] = []
  let i = 0
  let j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      out.push({ op: ' ', text: a[i++] })
      j++
    } else if (j >= b.length || (i < a.length && len[(i + 1) * w + j] >= len[i * w + j + 1])) out.push(del(a[i++]))
    else out.push(add(b[j++]))
  }
  return out
}

/** Lines added and removed by a call's edits. */
export function changes(t: Tool | undefined): { add: number; del: number } | null {
  if (!t?.edits?.length) return null
  const n = { add: 0, del: 0 }
  for (const e of t.edits)
    for (const l of diff(e.old, e.new)) {
      if (l.op === '+') n.add++
      if (l.op === '-') n.del++
    }
  return n
}

/** Whether a message in the transcript is the one the user just sent. The
 *  agent may have changed its spaces and punctuation on the way. */
export function sameMessage(sent: string, said: string): boolean {
  const letters = (s: string) => s.replace(/[^\p{L}\p{N}]/gu, '')
  return letters(sent) === letters(said)
}
