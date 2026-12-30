// How usage and budgets read (DESIGN §18). Shares are percentage points of
// a subscription window, estimated by the daemon.
import type { Agent, Budget, BudgetPatch, Context, QuotaWindow, Subagent, Tokens } from './types'

export function pct(v: number): string {
  if (!v) return '0 %'
  if (v < 0.1) return '<0.1 %'
  if (v < 10) return `${v.toFixed(1)} %`
  return `${Math.round(v)} %`
}

export function tokenCount(t?: Tokens): string {
  const n = t ? t.input + t.output + t.cache_read + t.cache_write : 0
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`
  if (n >= 1e3) return `${Math.round(n / 1e3)}k`
  return String(n)
}

/** A number of tokens, short: 950, 42k, 1.2M. */
export function short(n: number): string {
  if (n >= 1e6) return `${(n / 1e6).toFixed(n >= 1e7 ? 0 : 1)}M`
  if (n >= 1e3) return `${Math.round(n / 1e3)}k`
  return String(Math.max(0, Math.round(n)))
}

/** Current turn tokens shown next to the walking cat: "↑ 12k · ↓ 1.4k". */
export function turnTokensText(t?: Tokens): { label: string; title: string } | null {
  if (!t) return null
  const inp = t.input + t.cache_read + t.cache_write
  const out = t.output
  if (inp + out <= 0) return null
  const parts: string[] = []
  if (inp > 0) parts.push(`↑ ${short(inp)}`)
  if (out > 0) parts.push(`↓ ${short(out)}`)
  const cached = t.cache_read + t.cache_write
  const title =
    `Turn tokens: ${short(inp)} in` +
    (cached > 0 ? ` (${short(t.cache_read)} cache read, ${short(t.cache_write)} cache write)` : '') +
    ` · ${short(out)} out`
  return { label: parts.join(' · '), title }
}

/** What an agent runs on, for a chip: "Opus 5.5 · high"; '' if unknown. */
export function modelText(a: Pick<Agent, 'model' | 'effort' | 'running' | 'kind'>): string {
  if (a.kind === 'shell') return ''
  const model = a.running?.model || a.model || ''
  const effort = a.running?.effort || a.effort || ''
  return [model, effort].filter(Boolean).join(' · ')
}

/** How full a context window is, 0 to 1. */
export function contextFill(c?: Context): number {
  return c && c.size > 0 ? Math.min(1, Math.max(0, c.used / c.size)) : 0
}

/** ok below 60 %, warn below 85 %, over past it: when to think of compacting. */
export function contextLevel(c?: Context): Level {
  const f = contextFill(c)
  return f >= 0.85 ? 'over' : f >= 0.6 ? 'warn' : 'ok'
}

export const poolName: Record<string, string> = {
  claude: 'Claude',
  'agy-gemini': 'Antigravity · Gemini',
  'agy-3p': 'Antigravity · other models',
}

export type Level = 'ok' | 'warn' | 'over'

/** Where an agent stands against its 5-hour and weekly budgets. */
export function level(a: Pick<Agent, 'usage' | 'budget' | 'stopped'>): Level {
  const used5h = a.usage?.share_5h ?? 0
  const usedWk = a.usage?.share_week ?? 0
  const b = a.budget
  if (a.stopped || (b?.stop_pct && used5h >= b.stop_pct) || (b?.week_stop_pct && usedWk >= b.week_stop_pct)) return 'over'
  if ((b?.warn_pct && used5h >= b.warn_pct) || (b?.week_warn_pct && usedWk >= b.week_warn_pct)) return 'warn'
  return 'ok'
}

/** A subagent past the warning its agent's budget sets for each one. */
export function subOver(s: Subagent, b?: Budget): boolean {
  return !!b?.sub_warn_pct && (s.usage?.share_5h ?? 0) >= b.sub_warn_pct
}

/** How full the bar is: the share of the budget's stop (or warning) used. */
export function fill(used: number, b?: Budget): number {
  const top = b?.stop_pct || b?.warn_pct || 0
  if (!top) return 0
  return Math.min(1, Math.max(0, used / top))
}

/** Highest cap fill ratio across 5-hour and weekly windows (0..1). */
export function budgetFill(a: Pick<Agent, 'usage' | 'budget'>): number {
  const b = a.budget
  const f5h = fill(a.usage?.share_5h ?? 0, b)
  const wTop = b?.week_stop_pct || b?.week_warn_pct || 0
  const fWk = wTop ? Math.min(1, Math.max(0, (a.usage?.share_week ?? 0) / wTop)) : 0
  return Math.max(f5h, fWk)
}

/** Compact percentage without spaces: "0%", "<0.1%", "7.6%", "25%". */
export function compactPct(v: number): string {
  if (!v) return '0%'
  if (v < 0.1) return '<0.1%'
  if (v < 10) return `${Number(v.toFixed(1))}%`
  return `${Math.round(v)}%`
}

/** Plain literal trigger label for the limits chip in the agent toolbar. */
export function budgetChipLabel(a: Pick<Agent, 'usage' | 'budget' | 'stopped'>): string {
  const used5h = a.usage?.share_5h ?? 0
  const usedWk = a.usage?.share_week ?? 0
  const b = a.budget
  const stop5h = b?.stop_pct ?? 0
  const stopWk = b?.week_stop_pct ?? 0
  const ratio5h = stop5h > 0 ? used5h / stop5h : 0
  const ratioWk = stopWk > 0 ? usedWk / stopWk : 0

  if (stopWk > 0 && (ratioWk > ratio5h || (stop5h === 0 && (usedWk > 0 || used5h === 0)))) {
    return `Wk ${compactPct(usedWk)} / ${compactPct(stopWk)}`
  }
  if (stop5h > 0) {
    return `5h ${compactPct(used5h)} / ${compactPct(stop5h)}`
  }
  if (used5h > 0) {
    return `5h ${compactPct(used5h)}`
  }
  if (usedWk > 0) {
    return `Wk ${compactPct(usedWk)}`
  }
  return 'Limits'
}

/** A worktree name from a task: short, lowercase, letters, digits and -. */
export function worktreeSlug(task: string): string {
  const words = task
    .toLowerCase()
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[^a-z0-9]+/g, ' ')
    .trim()
    .split(' ')
    .filter(Boolean)
  let out = ''
  for (const w of words) {
    const next = out ? `${out}-${w}` : w
    if (next.length > 30) break
    out = next
  }
  return out || 'task'
}

export const validWorktree = (s: string) => /^[a-z0-9][a-z0-9-]{0,39}$/.test(s)

/** "in 1h 30m" until a window resets. */
export function resetsIn(w: QuotaWindow, now = Date.now() / 1000): string {
  const d = w.Resets - now
  if (!w.Resets || d <= 0) return ''
  const h = Math.floor(d / 3600)
  const m = Math.max(1, Math.floor((d % 3600) / 60))
  if (h >= 24) return `in ${Math.floor(h / 24)}d ${h % 24}h`
  return h ? `in ${h}h ${m}m` : `in ${m}m`
}

/** Takes a typed percentage: "20", "20 %", "7,5". */
/** Sends an agent's new budget, then hands the changed agent to onchange.
 *  (Written as `onchange?.(await api.changeAgent(…))`, nothing was sent at
 *  all without an onchange: `?.()` skips its arguments.) */
export async function saveBudget(
  api: { changeAgent(session: string, agent: string, p: BudgetPatch): Promise<Agent> },
  session: string,
  agent: string,
  p: BudgetPatch,
  onchange?: (a: Agent) => void,
): Promise<Agent> {
  const a = await api.changeAgent(session, agent, p)
  onchange?.(a)
  return a
}

export function parsePct(s: string): number | null {
  const v = Number(s.replace('%', '').replace(',', '.').trim())
  return s.trim() !== '' && Number.isFinite(v) && v >= 0 && v <= 1000 ? v : null
}
