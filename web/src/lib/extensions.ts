import type { ExtItem, ExtType } from './types'

// The extensions matrix (DESIGN §19.1): one row per extension, one column
// per agent of each device, so what is missing where shows at a glance.

export interface Place {
  dev: string // device url
  devName: string
  agent: string
}

export type CellState = 'same' | 'differs' | 'missing' | 'n/a'

export interface Cell {
  place: Place
  item?: ExtItem
  state: CellState
}

export interface Row {
  type: ExtType
  name: string
  description: string
  managed: string // set when no copy is Tofu's to share
  cells: Cell[]
}

export const typeLabel: Record<ExtType, string> = { skill: 'Skills', mcp: 'MCP servers', plugin: 'Plugins' }
export const typeOrder: ExtType[] = ['skill', 'mcp', 'plugin']

export const placeKey = (p: Place) => `${p.dev} ${p.agent}`

/** Whether an agent can hold this kind: plugins are Claude's only, for now. */
export function holds(agent: string, type: ExtType): boolean {
  return type !== 'plugin' || agent === 'claude'
}

export function rows(places: Place[], items: Map<string, ExtItem[]>): Row[] {
  const byRow = new Map<string, Row>()
  for (const p of places) {
    for (const it of items.get(placeKey(p)) ?? []) {
      if (it.agent !== p.agent) continue
      const k = `${it.type} ${it.name}`
      let r = byRow.get(k)
      if (!r) byRow.set(k, (r = { type: it.type, name: it.name, description: '', managed: '', cells: [] }))
      r.description ||= it.description ?? ''
      if (it.managed) r.managed = it.managed
    }
  }
  const out = [...byRow.values()]
  for (const r of out) {
    const present = places.map((p) => (items.get(placeKey(p)) ?? []).find((i) => i.agent === p.agent && i.type === r.type && i.name === r.name))
    const common = mostCommon(present.filter((i): i is ExtItem => !!i && !i.managed).map((i) => i.hash))
    r.cells = places.map((place, n) => {
      const item = present[n]
      let state: CellState
      if (!holds(place.agent, r.type)) state = 'n/a'
      else if (!item) state = 'missing'
      else state = item.managed || !common || item.hash === common ? 'same' : 'differs'
      return { place, item, state }
    })
  }
  return out.sort((a, b) => typeOrder.indexOf(a.type) - typeOrder.indexOf(b.type) || a.name.localeCompare(b.name))
}

function mostCommon(xs: string[]): string {
  const n = new Map<string, number>()
  let best = ''
  for (const x of xs) {
    n.set(x, (n.get(x) ?? 0) + 1)
    if (!best || n.get(x)! > n.get(best)!) best = x
  }
  return best
}

/** The copies that can be sent: not kept local, not someone else's, the
 * most common version first. */
export function sources(r: Row): Cell[] {
  const ok = r.cells.filter((c) => c.item && !c.item.local && !c.item.managed)
  return [...ok.filter((c) => c.state === 'same'), ...ok.filter((c) => c.state !== 'same')]
}

/** A cell the user may copy into. */
export function canReceive(r: Row, c: Cell): boolean {
  return !r.managed && (c.state === 'missing' || c.state === 'differs') && sources(r).some((s) => placeKey(s.place) !== placeKey(c.place))
}

export const agentLabel: Record<string, string> = { claude: 'Claude', agy: 'agy' }

/** The command an MCP server or plugin install will run, for the confirm
 * screen. Values are shown as names only. */
export function commandOf(agent: string, type: ExtType, name: string, ex: import('./types').ExtExport): string[] {
  if (type === 'plugin' && ex.plugin) {
    const m = ex.plugin.marketplace
    return [`claude plugin marketplace add ${m.repo ?? m.url ?? m.name}   (if missing)`, `claude plugin install --scope user ${name}`]
  }
  const s = ex.server
  if (type !== 'mcp' || !s) return []
  if (agent === 'claude') return [`claude mcp add-json --scope user ${name} <definition>`]
  const flags = [
    ...(s.transport !== 'stdio' ? ['--type http'] : []),
    ...(s.env ?? []).map((k) => `--env ${k}=…`),
    ...(s.headers ?? []).map((k) => `--header "${k}: …"`),
  ]
  const tail = s.transport === 'stdio' ? `${name} -- ${[s.command, ...(s.args ?? [])].join(' ')}` : `${name} ${s.url}`
  return [['agy mcp add', ...flags, tail].join(' ')]
}
