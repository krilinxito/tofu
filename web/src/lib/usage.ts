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

/** How to get a recent reading of a subscription. */
export const refreshHint = (pool: string): string =>
  pool === 'claude'
    ? 'Claude says it only when it answers in a terminal, in Tofu or outside it.'
    : 'Press Refresh. If it stays like this, open Antigravity and check that you are signed in.'

export type Level = 'ok' | 'warn' | 'over'

/** Where an agent stands against its own limits and its account's. */
export function level(a: Pick<Agent, 'usage' | 'budget' | 'stopped' | 'account'>): Level {
  const used5h = a.usage?.share_5h ?? 0
  const usedWk = a.usage?.share_week ?? 0
  const b = a.budget
  if (a.stopped || (b?.stop_pct && used5h >= b.stop_pct) || (b?.week_stop_pct && usedWk >= b.week_stop_pct)) return 'over'
  if (b?.account_stop_pct && a.account && a.account.used_5h >= b.account_stop_pct) return 'over'
  if ((tightest(a)?.used ?? 0) >= 90) return 'warn'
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

/** Compact percentage without spaces: "0%", "<0.1%", "7.6%", "25%". */
export function compactPct(v: number): string {
  if (!v) return '0%'
  if (v < 0.1) return '<0.1%'
  if (v < 10) return `${Number(v.toFixed(1))}%`
  return `${Math.round(v)}%`
}

/** Whether an agent's provider says how much of the subscription is used. */
export const reportsQuota = (kind: string) => kind === 'claude' || kind === 'agy'

/** The window of the account with the least left. */
export function tightest(a: Pick<Agent, 'account'>): { week: boolean; used: number } | null {
  if (!a.account) return null
  const { used_5h, used_week } = a.account
  return used_week > used_5h ? { week: true, used: used_week } : { week: false, used: used_5h }
}

/** The limits button: what is left of the account, "28% left". */
export function chipLabel(a: Pick<Agent, 'account' | 'kind'>): string {
  if (!reportsQuota(a.kind)) return 'No quota data'
  const t = tightest(a)
  if (!t) return 'Limits'
  const left = `${Math.max(0, 100 - Math.round(t.used))}% left`
  return t.week ? `Week ${left}` : left
}

/** Who used a window, in points of it: this agent, Tofu's others, the rest. */
export function splitWindow(w: QuotaWindow, share: number): { mine: number; others: number; rest: number; left: number } {
  const used = Math.min(100, Math.max(0, w.Used))
  const mine = Math.min(used, share)
  const tofu = Math.min(used, Math.max(mine, w.tofu ?? 0))
  return { mine, others: tofu - mine, rest: used - tofu, left: 100 - used }
}

/** A stopped agent's way on: raise each limit it reached. */
export function raiseTarget(a: Pick<Agent, 'usage' | 'budget' | 'account'>): { patch: BudgetPatch; label: string } {
  const up = (v: number) => Math.ceil(v + 10)
  const b = a.budget
  const patch: BudgetPatch = {}
  const labels: string[] = []
  const used5h = a.usage?.share_5h ?? 0
  const usedWk = a.usage?.share_week ?? 0
  const acct = a.account?.used_5h ?? 0
  if (b?.week_stop_pct && usedWk >= b.week_stop_pct) {
    patch.week_stop_pct = up(usedWk)
    labels.push(`Raise weekly cap to ${patch.week_stop_pct}%`)
  }
  if (b?.account_stop_pct && acct >= b.account_stop_pct) {
    // Past 100 % nothing can be used anyway: 0 takes the cap away.
    patch.account_stop_pct = up(acct) >= 100 ? 0 : up(acct)
    labels.push(patch.account_stop_pct ? `Raise account cap to ${patch.account_stop_pct}%` : 'Remove account cap')
  }
  if ((b?.stop_pct && used5h >= b.stop_pct) || !labels.length) {
    patch.stop_pct = up(used5h)
    labels.push(`Raise 5h cap to ${patch.stop_pct}%`)
  }
  return { patch, label: labels.length > 1 ? 'Raise caps (+10%)' : labels[0] }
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
