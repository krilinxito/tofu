import { describe, expect, it } from 'vitest'
import {
  budgetChipLabel,
  budgetFill,
  compactPct,
  contextFill,
  contextLevel,
  fill,
  level,
  modelText,
  parsePct,
  pct,
  resetsIn,
  saveBudget,
  short,
  subOver,
  tokenCount,
  turnTokensText,
  validWorktree,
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
    // Weekly limits also trigger warn/over and budgetFill picks the tighter window.
    expect(level({ usage: use(2, 10), budget })).toBe('warn')
    expect(level({ usage: use(2, 20), budget })).toBe('over')
    expect(budgetFill({ usage: use(3, 10), budget })).toBe(0.5)
    // Plain chip labels for 5h, weekly, capped, and uncapped states.
    expect(compactPct(7.64)).toBe('7.6%')
    expect(compactPct(25)).toBe('25%')
    expect(budgetChipLabel({ usage: use(0, 0), budget: { warn_pct: 0, stop_pct: 0, sub_warn_pct: 0 } })).toBe('Limits')
    expect(budgetChipLabel({ usage: use(7.6, 0), budget: { warn_pct: 0, stop_pct: 0, sub_warn_pct: 0 } })).toBe('5h 7.6%')
    expect(budgetChipLabel({ usage: use(7.6, 1), budget: { warn_pct: 15, stop_pct: 25, sub_warn_pct: 5 } })).toBe('5h 7.6% / 25%')
    expect(budgetChipLabel({ usage: use(2, 12), budget })).toBe('Wk 12% / 20%')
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
    const api = { changeAgent: async (s: string, a: string, p: object) => (sent.push([s, a, p]), { id: a } as never) }
    await saveBudget(api, 's1', 'a1', { stop_pct: 40 })
    expect(sent).toEqual([['s1', 'a1', { stop_pct: 40 }]])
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
