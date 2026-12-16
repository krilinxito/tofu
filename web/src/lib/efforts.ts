import type { Model } from './types'

// One model picker and one effort picker (DESIGN §13.3). Claude takes a
// model and `--effort`; agy lists each effort of a model as a model of its
// own ("Gemini 4 Neon (High)", id gemini-4-neon-high), so for those the
// effort picks the id and no `--effort` is sent.

const order = ['none', 'low', 'medium', 'high', 'xhigh', 'max']

/** A model as the picker shows it. */
export interface Choice {
  key: string // the model id, or `~<base>` for a model with efforts
  name: string
  // The ids of its efforts, for a model listed once per effort; empty for
  // a model that takes `--effort`.
  ids: Record<string, string>
  efforts: string[] // the keys of ids, low to high
}

/** Groups the models listed once per effort into one choice each, in the
 *  order they first appear. */
export function groupModels(ms: Model[]): Choice[] {
  const out: Choice[] = []
  const bases = new Map<string, Choice>()
  for (const m of ms) {
    if (!m.base || !m.effort) {
      out.push({ key: m.id, name: m.name, ids: {}, efforts: [] })
      continue
    }
    let c = bases.get(m.base)
    if (!c) {
      c = { key: `~${m.base}`, name: m.base, ids: {}, efforts: [] }
      bases.set(m.base, c)
      out.push(c)
    }
    c.ids[m.effort] = m.id
  }
  for (const c of bases.values()) c.efforts = Object.keys(c.ids).sort((a, b) => order.indexOf(a) - order.indexOf(b))
  return out
}

/** The choice a model id belongs to, and the effort the id fixes. */
export function choiceOf(cs: Choice[], model?: string): { choice?: Choice; fixed?: string } {
  if (!model) return {}
  for (const c of cs) {
    if (c.key === model && !c.efforts.length) return { choice: c }
    const e = c.efforts.find((x) => c.ids[x] === model)
    if (e) return { choice: c, fixed: e }
  }
  return {}
}

/** The id to start a choice with: its own, or one of its efforts (the one
 *  asked for if it has it, else high, else the middle one). */
export function idFor(c: Choice, effort?: string): string {
  if (!c.efforts.length) return c.key
  const e = effort && c.ids[effort] ? effort : c.ids.high ? 'high' : c.efforts[Math.floor(c.efforts.length / 2)]
  return c.ids[e]
}
