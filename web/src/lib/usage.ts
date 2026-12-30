// How usage and budgets read (DESIGN §18). Shares are percentage points of
// a subscription window, estimated by the daemon.
import type { Account, Agent, Budget, BudgetPatch, Context, LimitsPatch, QuotaWindow, Session, Subagent, Tokens } from './types'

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
  codex: 'Codex',
}

/** How long a window lasts, in words: "5 hours", "week", "day", "30 days". */
export function windowName(w?: Pick<QuotaWindow, 'Window' | 'Minutes'>): string {
  const min = w?.Minutes
  if (!min) return w?.Window === 'week' ? 'week' : '5 hours'
  if (min === 1440) return 'day'
  return min % 1440 === 0 ? `${min / 1440} days` : `${Number((min / 60).toFixed(1))} hours`
}

/** The same for the short window of an agent's account. */
export const shortWindow = (a?: Pick<Account, 'short_minutes'>): string => windowName({ Window: '5h', Minutes: a?.short_minutes })

/** How to get a recent reading of a subscription. */
export const refreshHint = (pool: string): string =>
  pool === 'claude'
    ? 'Claude says it only when it answers in a terminal, in Tofu or outside it.'
    : `Press Refresh. If it stays like this, open ${pool === 'codex' ? 'Codex' : 'Antigravity'} and check that you are signed in.`

export type Level = 'ok' | 'warn' | 'over'

/** Where an agent stands against its own limits and its account's. */
export function level(a: Limited & Pick<Agent, 'stopped'>): Level {
  const used5h = a.usage?.share_5h ?? 0
  const usedWk = a.usage?.share_week ?? 0
  const b = a.budget
  if (a.stopped || limitsOf(a).some((l) => l.used >= l.at)) return 'over'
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

/** Whether an agent's provider says how much of the subscription is used.
 *  Codex does with a ChatGPT plan, not with an API key. */
export const reportsQuota = (a: { kind?: string; account?: Account }) =>
  a.kind === 'claude' || a.kind === 'agy' || (a.kind === 'codex' && !!a.account)

/** The window of the account with the least left. */
export function tightest(a: Pick<Agent, 'account'>): { week: boolean; used: number } | null {
  if (!a.account) return null
  const { used_5h, used_week } = a.account
  return used_week > used_5h ? { week: true, used: used_week } : { week: false, used: used_5h }
}

/** Dollars, short: "$0", "$0.004", "$1.20". */
export function usd(v: number): string {
  if (!v) return '$0'
  return v < 0.01 ? `$${Number(v.toPrecision(1))}` : `$${v.toFixed(2)}`
}

const allTokens = (t?: Tokens) => (t ? t.input + t.output + t.cache_read + t.cache_write : 0)

/** The limits button: what is left of the account, "28% left"; for a
 *  provider without quota, what the agent used. */
export function chipLabel(a: Pick<Agent, 'account' | 'kind'> & Partial<Pick<Agent, 'usage' | 'cost_usd'>>): string {
  if (!reportsQuota(a)) return a.cost_usd ? usd(a.cost_usd) : `${short(allTokens(a.usage?.tokens))} tokens`
  const t = tightest(a)
  if (!t) return 'Limits'
  const left = `${Math.max(0, 100 - Math.round(t.used))}% left`
  return t.week ? `Week ${left}` : left
}

/** Who used a window, in points of it: this agent, the others of its
 *  session, Tofu's others, the rest. */
export function splitWindow(w: QuotaWindow, share: number, session = 0): { mine: number; session: number; others: number; rest: number; left: number } {
  const used = Math.min(100, Math.max(0, w.Used))
  const mine = Math.min(used, share)
  const together = Math.min(used, Math.max(mine, session))
  const tofu = Math.min(used, Math.max(together, w.tofu ?? 0))
  return { mine, session: together - mine, others: tofu - together, rest: used - tofu, left: 100 - used }
}

type StopKey = 'stop_tokens' | 'stop_usd' | 'stop_pct' | 'week_stop_pct' | 'session_stop_pct' | 'account_stop_pct' | 'account_week_stop_pct'
type Limited = Pick<Agent, 'usage' | 'budget' | 'account'> & { kind?: string; cost_usd?: number }

/** A limit that is on: where it stops the agent and how much is used. */
export interface Limit {
  key: StopKey
  at: number
  used: number
  of: string // what it is a part of: "this session's 5 hours"
}

/** "5 hours", but "the day". */
export const article = (span: string) => (/^\d/.test(span) ? span : `the ${span}`)

/** The limits that can stop an agent. */
export function limitsOf(a: Limited): Limit[] {
  const b = a.budget
  const span = shortWindow(a.account)
  const own: [StopKey, number | undefined, string][] = [
    ['stop_tokens', allTokens(a.usage?.tokens), 'this agent’s tokens'],
    ['stop_usd', a.cost_usd ?? 0, 'this agent’s cost'],
  ]
  const pcts: [StopKey, number | undefined, string][] = [
    ['stop_pct', a.usage?.share_5h ?? 0, `this agent’s share of ${article(span)}`],
    ['week_stop_pct', a.usage?.share_week ?? 0, 'this agent’s share of the week'],
    ['session_stop_pct', a.account?.session_5h, `this session’s share of ${article(span)}`],
    ['account_stop_pct', a.account?.used_5h, `the account’s ${span}`],
    ['account_week_stop_pct', a.account?.used_week, 'the account’s week'],
  ]
  const all = a.kind && !reportsQuota(a) ? own : [...pcts, ...own]
  return all.flatMap(([key, used, of]) => (b?.[key] && used !== undefined ? [{ key, at: b[key]!, used, of }] : []))
}

/** An amount of a limit, in its unit: "20%", "200k tokens", "$1.50". */
export function amount(key: StopKey, v: number): string {
  return key === 'stop_tokens' ? `${short(v)} tokens` : key === 'stop_usd' ? usd(v) : compactPct(v)
}

// What is left before a limit, as points of a hundred.
const left = (l: Limit) => (l.key === 'stop_tokens' || l.key === 'stop_usd' ? 100 - (100 * l.used) / l.at : l.at - l.used)

/** The limit with the least left before it stops the agent. */
export function nextStop(a: Limited): Limit | null {
  return limitsOf(a).sort((x, y) => left(x) - left(y))[0] ?? null
}

/** Why an agent is stopped: "this session’s share of 5 hours reached 20%". */
export function stopReason(a: Limited): string {
  const hit = limitsOf(a).filter((l) => l.used >= l.at)
  return hit.map((l) => `${l.of} reached ${amount(l.key, l.at)}`).join(' and ')
}

const raiseLabel: Record<StopKey, [string, string]> = {
  stop_tokens: ['Raise its limit to', ''],
  stop_usd: ['Raise its limit to', ''],
  stop_pct: ['Raise its 5h limit to', ''],
  week_stop_pct: ['Raise its weekly limit to', ''],
  session_stop_pct: ['Raise the session limit to', ''],
  account_stop_pct: ['Raise the account limit to', 'Remove the account limit'],
  account_week_stop_pct: ['Raise the week limit to', 'Remove the week limit'],
}

/** A stopped agent's way on: raise each limit it reached. */
export function raiseTarget(a: Limited): { patch: BudgetPatch; label: string } {
  // Half as much again in tokens and dollars, ten points in percent.
  const up = (key: StopKey, v: number) =>
    key === 'stop_tokens' ? Math.ceil((v * 1.5) / 1000) * 1000 : key === 'stop_usd' ? Math.ceil(v * 150) / 100 : Math.ceil(v + 10)
  const hit = limitsOf(a).filter((l) => l.used >= l.at)
  if (!hit.length) hit.push({ key: 'stop_pct', at: 0, used: a.usage?.share_5h ?? 0, of: '' })
  const patch: BudgetPatch = {}
  for (const { key, used } of hit) {
    // Past 100 % of the account nothing can be used anyway: 0 takes the limit away.
    patch[key] = raiseLabel[key][1] && up(key, used) >= 100 ? 0 : up(key, used)
  }
  const key = hit[0].key
  const label = patch[key] ? `${raiseLabel[key][0]} ${amount(key, patch[key]!)}` : raiseLabel[key][1]
  return { patch, label: hit.length > 1 ? 'Raise its limits' : label }
}

/** What a session used of each subscription's 5 hours. They don't add up:
 *  each is a part of another account. */
export function sessionUse(agents: Pick<Agent, 'account'>[]): { pool: string; used: number; of: string }[] {
  const by = new Map<string, number>()
  const spans = new Map<string, string>()
  for (const { account } of agents) {
    if (!account) continue
    by.set(account.pool, Math.max(by.get(account.pool) ?? 0, account.session_5h ?? 0))
    spans.set(account.pool, article(shortWindow(account)))
  }
  return [...by].map(([pool, used]) => ({ pool, used, of: spans.get(pool)! })).sort((x, y) => x.pool.localeCompare(y.pool))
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

/** Sends changed limits, the session's to the session and the rest to the
 *  agent, then hands the changed agent to onchange. */
export async function saveBudget(
  api: {
    changeAgent(session: string, agent: string, p: BudgetPatch): Promise<Agent>
    setSessionLimits(session: string, p: LimitsPatch): Promise<Session>
  },
  session: string,
  agent: string,
  p: BudgetPatch,
  onchange?: (a: Agent) => void,
): Promise<Agent | undefined> {
  const { session_stop_pct, account_week_stop_pct, ...own } = p
  const limits: LimitsPatch = {}
  if (session_stop_pct !== undefined) limits.session_stop_pct = session_stop_pct
  if (account_week_stop_pct !== undefined) limits.account_week_stop_pct = account_week_stop_pct
  let a: Agent | undefined
  if (Object.keys(limits).length) a = (await api.setSessionLimits(session, limits)).agents.find((x) => x.id === agent)
  if (Object.keys(own).length) a = await api.changeAgent(session, agent, own)
  if (a) onchange?.(a)
  return a
}

/** Takes a typed percentage: "20", "20 %", "7,5". */
export function parsePct(s: string): number | null {
  const v = Number(s.replace('%', '').replace(',', '.').trim())
  return s.trim() !== '' && Number.isFinite(v) && v >= 0 && v <= 1000 ? v : null
}

/** Takes a typed number of tokens: "200000", "200k", "1.5M"; '' is 0, off. */
export function parseTokens(s: string): number | null {
  const m = /^(\d+(?:[.,]\d+)?)\s*([km]?)$/i.exec(s.trim())
  if (!s.trim()) return 0
  if (!m) return null
  return Math.round(Number(m[1].replace(',', '.')) * ({ k: 1e3, m: 1e6 }[m[2].toLowerCase()] ?? 1))
}

/** Takes typed dollars: "2", "$1.50", "0,5"; '' is 0, off. */
export function parseUsd(s: string): number | null {
  const v = Number(s.replace('$', '').replace(',', '.').trim())
  return Number.isFinite(v) && v >= 0 && v <= 1e6 ? v : null
}
