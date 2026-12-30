import { describe, expect, it } from 'vitest'
import {
  chipLabel,
  compactPct,
  contextFill,
  contextLevel,
  fill,
  level,
  limitsOf,
  modelText,
  nextStop,
  parsePct,
  parseTokens,
  parseUsd,
  pct,
  raiseTarget,
  resetsIn,
  saveBudget,
  sessionUse,
  short,
  stopReason,
  splitWindow,
  subOver,
  tokenCount,
  turnTokensText,
  validWorktree,
  windowName,
  worktreeSlug,
} from './usage'

const use = (share_5h: number, share_week = 0) => ({
  tokens: { input: 0, output: 0, cache_read: 0, cache_write: 0 },
  share_5h,
  share_week,
})
const budget = { warn_pct: 15, stop_pct: 30, sub_warn_pct: 5, week_warn_pct: 10, week_stop_pct: 20 }

describe('usage', () => {
  it('formats', () => {
    expect([pct(0), pct(0.04), pct(4.04), pct(12.6)]).toEqual(['0 %', '<0.1 %', '4.0 %', '13 %'])
    expect(tokenCount({ input: 1_000_000, output: 200_000, cache_read: 0, cache_write: 0 })).toBe('1.2M')
    expect(tokenCount({ input: 300, output: 0, cache_read: 1500, cache_write: 0 })).toBe('2k')
    expect(tokenCount(undefined)).toBe('0')
  })
  it('tells where an agent stands', () => {
    expect(level({ usage: use(3), budget })).toBe('ok')
    expect(level({ usage: use(15), budget })).toBe('warn')
    expect(level({ usage: use(31), budget })).toBe('over')
    expect(level({ usage: use(1), budget, stopped: true })).toBe('over')
    expect(level({ usage: use(99), budget: { warn_pct: 0, stop_pct: 0, sub_warn_pct: 0 } })).toBe('ok')
    expect(subOver({ id: 's', type: '', description: '', state: 'working', started_at: 0, usage: use(5) }, budget)).toBe(true)
    expect(fill(15, budget)).toBe(0.5)
    expect(fill(60, budget)).toBe(1)
    expect(fill(5, { warn_pct: 10, stop_pct: 0, sub_warn_pct: 0 })).toBe(0.5)
    // Weekly limits also trigger warn/over .
    expect(level({ usage: use(2, 10), budget })).toBe('warn')
    expect(level({ usage: use(2, 20), budget })).toBe('over')
    // The account's cap counts whoever used it.
    const account = { pool: 'claude', used_5h: 66, used_week: 10 }
    expect(level({ usage: use(1), budget: { ...budget, account_stop_pct: 65 }, account })).toBe('over')
    expect(level({ usage: use(1), budget: { ...budget, account_stop_pct: 70 }, account })).toBe('ok')
    expect(level({ usage: use(1), budget, account: { ...account, used_5h: 91 } })).toBe('warn')
    expect(compactPct(7.64)).toBe('7.6%')
    expect(compactPct(25)).toBe('25%')
  })
  it('names worktrees after tasks', () => {
    expect(worktreeSlug('Arregla el login de Google, ¡ya!')).toBe('arregla-el-login-de-google-ya')
    expect(worktreeSlug('Write tests for the whole usage tracker and more words')).toBe('write-tests-for-the-whole')
    expect(worktreeSlug('¿?')).toBe('task')
    expect(validWorktree(worktreeSlug('Añadir modo oscuro'))).toBe(true)
    expect(validWorktree('../x')).toBe(false)
    expect(validWorktree('Fix')).toBe(false)
  })
  it('reads percentages', () => {
    expect([parsePct('20'), parsePct('7,5 %'), parsePct(''), parsePct('-1'), parsePct('x')]).toEqual([20, 7.5, null, null, null])
  })
  it('says when a window resets', () => {
    const w = { Pool: 'claude', Window: '5h', Used: 1, Resets: 1000 + 5400, at: 0 }
    expect(resetsIn(w, 1000)).toBe('in 1h 30m')
    expect(resetsIn({ ...w, Resets: 0 }, 1000)).toBe('')
  })
  it('reads context windows', () => {
    expect(short(950)).toBe('950')
    expect(short(42_400)).toBe('42k')
    expect(short(1_048_576)).toBe('1.0M')
    expect(short(12_000_000)).toBe('12M')
    expect(contextFill(undefined)).toBe(0)
    expect(contextFill({ used: 50_000, size: 200_000 })).toBe(0.25)
    expect(contextFill({ used: 5, size: 0 })).toBe(0)
    expect(contextFill({ used: 300_000, size: 200_000 })).toBe(1)
    expect(contextLevel({ used: 100_000, size: 200_000 })).toBe('ok')
    expect(contextLevel({ used: 130_000, size: 200_000 })).toBe('warn')
    expect(contextLevel({ used: 180_000, size: 200_000 })).toBe('over')
  })
})

describe('limits', () => {
  const account = { pool: 'claude', used_5h: 72, used_week: 41 }
  it('says what is left of the account', () => {
    expect(chipLabel({ kind: 'claude', account })).toBe('28% left')
    expect(chipLabel({ kind: 'claude', account: { ...account, used_week: 95 } })).toBe('Week 5% left')
    expect(chipLabel({ kind: 'claude' })).toBe('Limits')
    expect(chipLabel({ kind: 'codex' })).toBe('0 tokens')
    // With a plan it says what is left, and its window may last a day.
    const day = { pool: 'codex', used_5h: 30, used_week: 0, session_5h: 12, short_minutes: 1440 }
    expect(chipLabel({ kind: 'codex', account: day })).toBe('70% left')
    expect(limitsOf({ kind: 'codex', usage: use(1), account: day, budget: { ...budget, session_stop_pct: 20 } }).at(-1)!.of).toBe('this session’s share of the day')
    expect(sessionUse([{ account: day }, { account }])).toEqual([
      { pool: 'claude', used: 0, of: '5 hours' },
      { pool: 'codex', used: 12, of: 'the day' },
    ])
    expect([300, 1440, 10080, 90].map((Minutes) => windowName({ Window: '5h', Minutes }))).toEqual(['5 hours', 'day', '7 days', '1.5 hours'])
  })
  it('says who used it', () => {
    const w = { Pool: 'claude', Window: '5h', Used: 72, Resets: 0, at: 0, tofu: 57 }
    expect(splitWindow(w, 22)).toEqual({ mine: 22, session: 0, others: 35, rest: 15, left: 28 })
    expect(splitWindow(w, 22, 30)).toEqual({ mine: 22, session: 8, others: 27, rest: 15, left: 28 })
    // Estimates never add up to more than what was reported.
    expect(splitWindow({ ...w, tofu: undefined }, 90)).toEqual({ mine: 72, session: 0, others: 0, rest: 0, left: 28 })
  })
  it('raises the limits that were reached', () => {
    expect(raiseTarget({ usage: use(31), budget }).patch).toEqual({ stop_pct: 41 })
    expect(raiseTarget({ usage: use(2, 20), budget }).patch).toEqual({ week_stop_pct: 30 })
    expect(raiseTarget({ usage: use(2), budget: { ...budget, account_stop_pct: 65 }, account }).patch).toEqual({ account_stop_pct: 82 })
    expect(raiseTarget({ usage: use(2), budget: { ...budget, account_stop_pct: 65 }, account: { ...account, used_5h: 93 } })).toEqual({
      patch: { account_stop_pct: 0 },
      label: 'Remove the account limit',
    })
    const acc = { ...account, session_5h: 21 }
    const own = { ...budget, session_stop_pct: 20, account_week_stop_pct: 40 }
    expect(raiseTarget({ usage: use(2), budget: { ...budget, session_stop_pct: 20 }, account: acc })).toEqual({
      patch: { session_stop_pct: 31 },
      label: 'Raise the session limit to 31%',
    })
    expect(raiseTarget({ usage: use(2), budget: own, account: acc }).patch).toEqual({ session_stop_pct: 31, account_week_stop_pct: 51 })
    expect(stopReason({ usage: use(2), budget: { ...budget, session_stop_pct: 20 }, account: acc })).toBe('this session’s share of 5 hours reached 20%')
  })
  it('says which limit comes first', () => {
    const acc = { ...account, session_5h: 18 }
    expect(nextStop({ usage: use(2), budget: { ...budget, session_stop_pct: 20 }, account: acc })?.key).toBe('session_stop_pct')
    expect(nextStop({ usage: use(2), budget: { warn_pct: 15, stop_pct: 0, sub_warn_pct: 0 } })).toBe(null)
  })
  it('keeps subscriptions apart', () => {
    const agents = [
      { account: { ...account, session_5h: 4 } },
      { account: { ...account, session_5h: 4 } },
      { account: { pool: 'agy-gemini', used_5h: 1, used_week: 1, session_5h: 1 } },
      {},
    ]
    expect(sessionUse(agents)).toEqual([
      { pool: 'agy-gemini', used: 1, of: '5 hours' },
      { pool: 'claude', used: 4, of: '5 hours' },
    ])
  })
})

describe('modelText', () => {
  it('prefers what the agent reports over what it was started with', () => {
    expect(modelText({ kind: 'claude', model: 'opus', effort: 'high' })).toBe('opus · high')
    expect(modelText({ kind: 'claude', model: 'opus', effort: 'high', running: { model: 'Opus 5.5' } })).toBe('Opus 5.5 · high')
    expect(modelText({ kind: 'agy', running: { model: 'Gemini 4 Neon (High)', effort: 'high' } })).toBe('Gemini 4 Neon (High) · high')
    expect(modelText({ kind: 'claude' })).toBe('')
    expect(modelText({ kind: 'shell', model: 'x' })).toBe('')
  })
})

describe('saveBudget', () => {
  // Regression: the budget meter changed the field but never sent it when
  // nobody listened for the change (`onchange?.(await …)` skips its argument).
  it('sends the change even without onchange', async () => {
    const sent: unknown[] = []
    const api = { changeAgent: async (s: string, a: string, p: object) => (sent.push([s, a, p]), { id: a } as never), setSessionLimits: async (s: string, p: object) => (sent.push([s, p]), { agents: [{ id: 'a1' }] } as never) }
    await saveBudget(api, 's1', 'a1', { stop_pct: 40 })
    expect(sent).toEqual([['s1', 'a1', { stop_pct: 40 }]])
    await saveBudget(api, 's1', 'a1', { session_stop_pct: 20 })
    expect(sent.pop()).toEqual(['s1', { session_stop_pct: 20 }])
    let got = ''
    await saveBudget(api, 's1', 'a2', { warn_pct: 10 }, (a) => (got = a.id))
    expect(got).toBe('a2')
  })
})

describe('turnTokensText', () => {
  it('formats live turn input (including cache) and output tokens', () => {
    expect(turnTokensText(undefined)).toBeNull()
    expect(turnTokensText({ input: 0, output: 0, cache_read: 0, cache_write: 0 })).toBeNull()
    expect(turnTokensText({ input: 100, output: 1400, cache_read: 10_000, cache_write: 1900 })?.label).toBe('↑ 12k · ↓ 1k')
    expect(turnTokensText({ input: 0, output: 250, cache_read: 0, cache_write: 0 })?.label).toBe('↓ 250')
  })
})

describe('limits in tokens and dollars', () => {
  const tokens = { input: 90_000, output: 1000, cache_read: 9000, cache_write: 0 }
  const oc = { kind: 'opencode', usage: { tokens, share_5h: 0, share_week: 0 }, budget: { ...budget, stop_tokens: 100_000, stop_usd: 2 }, cost_usd: 0.5 }

  it('stops at the first one reached, and ignores percentages', () => {
    expect(limitsOf(oc).map((l) => l.key)).toEqual(['stop_tokens', 'stop_usd'])
    expect(nextStop(oc)?.key).toBe('stop_tokens')
    expect(stopReason(oc)).toBe('this agent’s tokens reached 100k tokens')
    expect(raiseTarget(oc)).toEqual({ patch: { stop_tokens: 150_000 }, label: 'Raise its limit to 150k tokens' })
    expect(level(oc)).toBe('over')
  })

  it('says what was used instead of what is left', () => {
    expect(chipLabel({ kind: 'opencode', usage: oc.usage })).toBe('100k tokens')
    expect(chipLabel({ kind: 'opencode', usage: oc.usage, cost_usd: 0.5 })).toBe('$0.50')
  })

  it('reads typed amounts', () => {
    expect(['200k', '1.5M', '1200', '', 'x', '-1'].map(parseTokens)).toEqual([200_000, 1_500_000, 1200, 0, null, null])
    expect(['$1.50', '0,5', '', 'x', '-1'].map(parseUsd)).toEqual([1.5, 0.5, 0, null, null])
  })
})
