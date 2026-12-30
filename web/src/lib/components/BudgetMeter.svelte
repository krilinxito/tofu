<script lang="ts">
  import type { Daemon } from '../api'
  import type { Agent, BudgetPatch, QuotaWindow } from '../types'
  import {
    budgetChipLabel,
    budgetFill,
    compactPct,
    level,
    parsePct,
    poolName,
    resetsIn,
    saveBudget,
    subOver,
    tokenCount,
  } from '../usage'
  import Icon from './Icon.svelte'

  // Account-wide 5-hour & weekly subscription usage alongside this agent's own
  // share and auto-stop caps (DESIGN §18, ADR 0041).
  let { api, session, agent, onchange }: { api: Daemon; session: string; agent: Agent; onchange?: (a: Agent) => void } =
    $props()

  let open = $state(false)
  let error = $state('')
  let btnEl: HTMLButtonElement | undefined = $state()
  let popStyle = $state('')

  function placePop() {
    if (!btnEl) return
    const r = btnEl.getBoundingClientRect()
    const w = Math.min(352, window.innerWidth - 24)
    const left = Math.max(12, Math.min(r.right - w, window.innerWidth - w - 12))
    const top = Math.min(r.bottom + 6, Math.max(12, window.innerHeight - 440))
    popStyle = `top:${Math.round(top)}px;left:${Math.round(left)}px;width:${Math.round(w)}px;`
  }

  $effect(() => {
    if (!open) return
    placePop()
    const sync = () => placePop()
    window.addEventListener('resize', sync)
    window.addEventListener('scroll', sync, true)
    return () => {
      window.removeEventListener('resize', sync)
      window.removeEventListener('scroll', sync, true)
    }
  })

  const used5h = $derived(agent.usage?.share_5h ?? 0)
  const usedWeek = $derived(agent.usage?.share_week ?? 0)
  const lv = $derived(level(agent))
  const b = $derived(agent.budget)
  const chipLabel = $derived(budgetChipLabel(agent))
  const barFill = $derived(budgetFill(agent))
  const subs = $derived((agent.subagents ?? []).filter((s) => s.usage).sort((x, y) => y.usage!.share_5h - x.usage!.share_5h))

  // Account-wide windows (both 5h and weekly) for this agent's provider.
  let windows = $state<QuotaWindow[]>([])
  const agentKind = $derived(agent.kind)
  $effect(() => {
    if (!open) return
    const kind = agentKind
    api
      .usage()
      .then((r) => {
        windows = r.windows.filter((w) => (kind === 'claude' ? w.Pool === 'claude' : w.Pool.startsWith('agy')))
      })
      .catch(() => (windows = []))
  })

  const poolGroups = $derived.by(() => {
    const out: { pool: string; five?: QuotaWindow; week?: QuotaWindow }[] = []
    for (const w of windows) {
      let g = out.find((x) => x.pool === w.Pool)
      if (!g) out.push((g = { pool: w.Pool }))
      if (w.Window === '5h') g.five = w
      else if (w.Window === 'week') g.week = w
    }
    return out
  })

  function weekResetLabel(w: QuotaWindow): string {
    if (!w.Resets) return ''
    const now = Date.now() / 1000
    const diff = w.Resets - now
    if (diff <= 0) return ''
    if (diff >= 24 * 3600) {
      const day = new Date(w.Resets * 1000).toLocaleDateString(undefined, { weekday: 'short' })
      return `resets ${day}`
    }
    const rel = resetsIn(w, now)
    return rel ? `resets ${rel}` : ''
  }

  async function save(p: BudgetPatch) {
    error = ''
    try {
      await saveBudget(api, session, agent.id, p, onchange)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  type BudgetKey = 'warn_pct' | 'stop_pct' | 'week_warn_pct' | 'week_stop_pct' | 'sub_warn_pct'
  function field(key: BudgetKey, e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = parsePct(el.value)
    const current = b?.[key] ?? 0
    if (v === null) {
      el.value = String(current)
      return
    }
    if (v !== current) save({ [key]: v })
  }
</script>

<div class="wrap">
  <button
    bind:this={btnEl}
    class="chip {lv}"
    title="5-hour and weekly usage limits"
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    <span class="mini"><span style:width="{barFill * 100}%"></span></span>
    <span class="num">{chipLabel}</span>
  </button>

  {#if open}
    <div class="scrim" role="presentation" onclick={() => (open = false)}></div>
    <div class="pop surface" role="dialog" aria-label="Usage and limits" style={popStyle}>
      <header>
        <Icon name="gauge" size={16} />
        <strong>Usage and limits</strong>
        <span class="grow"></span>
        <button class="btn icon small-btn" title="Close" onclick={() => (open = false)}><Icon name="x" size={14} /></button>
      </header>

      <!-- Section 1: Whole account -->
      <section class="sec">
        <div class="sec-head">Your account <span class="muted">all sessions</span></div>
        {#if poolGroups.length > 0}
          {#each poolGroups as g (g.pool)}
            {#if poolGroups.length > 1}
              <div class="pool-title muted small">{poolName[g.pool] ?? g.pool}</div>
            {/if}
            {#if g.five}
              <div class="acct-row">
                <span class="acct-name">5-hour window</span>
                <span class="abar"><span style:width="{Math.min(100, g.five.Used)}%" class:hot={g.five.Used >= 90}></span></span>
                <span class="num small">{Math.round(g.five.Used)}%</span>
              </div>
              {#if resetsIn(g.five)}
                <div class="acct-meta muted small">Resets {resetsIn(g.five)}</div>
              {/if}
            {/if}
            {#if g.week}
              <div class="acct-row">
                <span class="acct-name">Weekly window</span>
                <span class="abar"><span style:width="{Math.min(100, g.week.Used)}%" class:hot={g.week.Used >= 90}></span></span>
                <span class="num small">{Math.round(g.week.Used)}%</span>
              </div>
              {#if weekResetLabel(g.week)}
                <div class="acct-meta muted small">{weekResetLabel(g.week)}</div>
              {/if}
            {/if}
          {/each}
          {#if windows.some((w) => w.Used >= 90)}
            <p class="muted small warn-note">Nearly full. At 100% the provider pauses all sessions until reset.</p>
          {/if}
        {:else}
          <p class="muted small">Account usage appears after the next status update.</p>
        {/if}
      </section>

      <!-- Section 2: Used by this agent -->
      <section class="sec">
        <div class="sec-head">Used by this agent</div>
        <div class="agent-rows">
          <div class="agent-row">
            <span class="muted">5-hour window</span>
            <span class="num"><strong>{compactPct(used5h)}</strong> of account</span>
            {#if b?.stop_pct}
              <span class="muted small num">{compactPct(Math.max(0, b.stop_pct - used5h))} left</span>
            {/if}
          </div>
          <div class="agent-row">
            <span class="muted">Weekly window</span>
            <span class="num"><strong>{compactPct(usedWeek)}</strong> of account</span>
            {#if b?.week_stop_pct}
              <span class="muted small num">{compactPct(Math.max(0, b.week_stop_pct - usedWeek))} left</span>
            {/if}
          </div>
          <div class="agent-row">
            <span class="muted">Tokens</span>
            <span class="num">{tokenCount(agent.usage?.tokens)}</span>
          </div>
        </div>
      </section>

      <!-- Section 3: Auto-stop limits for this agent -->
      <section class="sec">
        <div class="sec-head">
          <span>Auto-stop limits for this agent</span>
          {#if b?.custom}
            <button class="link small" onclick={() => save({ default: true })}>Use defaults</button>
          {/if}
        </div>
        <div class="cap-grid">
          <div class="cap-col">
            <div class="cap-title">5-hour cap</div>
            <label>
              <span>Warn %</span>
              <input inputmode="decimal" value={b?.warn_pct ?? 0} onchange={(e) => field('warn_pct', e)} />
            </label>
            <label>
              <span>Stop %</span>
              <input inputmode="decimal" value={b?.stop_pct ?? 0} onchange={(e) => field('stop_pct', e)} />
            </label>
          </div>
          <div class="cap-col">
            <div class="cap-title">Weekly cap</div>
            <label>
              <span>Warn %</span>
              <input inputmode="decimal" value={b?.week_warn_pct ?? 0} onchange={(e) => field('week_warn_pct', e)} />
            </label>
            <label>
              <span>Stop %</span>
              <input inputmode="decimal" value={b?.week_stop_pct ?? 0} onchange={(e) => field('week_stop_pct', e)} />
            </label>
          </div>
        </div>
        <label class="sub-row">
          <span>Subagent warn %</span>
          <input inputmode="decimal" value={b?.sub_warn_pct ?? 0} onchange={(e) => field('sub_warn_pct', e)} />
        </label>
        <p class="muted small hint">0 = off. Stops only this agent when its own usage reaches the cap.</p>
      </section>

      {#if subs.length}
        <ul class="subs">
          {#each subs.slice(0, 6) as s (s.id)}
            <li class:warn={subOver(s, b)}>
              <span class="name">{s.description || s.type || 'Subagent'}</span>
              <span class="num">{compactPct(s.usage!.share_5h)}</span>
              <span class="muted num">{tokenCount(s.usage!.tokens)}</span>
            </li>
          {/each}
        </ul>
      {/if}
      {#if error}<p class="error">{error}</p>{/if}
    </div>
  {/if}
</div>

<style>
  .wrap {
    position: relative;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 24px;
    padding: 0 9px;
    border: 0;
    border-radius: 5px;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
    white-space: nowrap;
  }
  .chip:hover,
  .chip[aria-expanded='true'] {
    background: var(--bg-hover);
  }
  .mini {
    width: 24px;
    height: 5px;
    border-radius: 3px;
    background: var(--line);
    overflow: hidden;
  }
  .mini span {
    display: block;
    height: 100%;
    background: var(--fg-soft);
  }
  .warn .mini span {
    background: var(--amber);
  }
  .over .mini span {
    background: var(--red);
  }
  .chip.warn {
    color: var(--amber);
  }
  .chip.over {
    color: var(--red);
  }
  .scrim {
    position: fixed;
    inset: 0;
    z-index: calc(var(--z-popover, 110) - 1);
  }
  .pop {
    position: fixed;
    z-index: var(--z-popover, 110);
    width: min(352px, calc(100vw - 24px));
    max-height: calc(100vh - 24px);
    overflow-y: auto;
    padding: 12px 14px;
    border-radius: 10px;
    font-size: 13px;
    color: var(--fg);
  }
  header {
    display: flex;
    align-items: center;
    gap: 7px;
    margin-bottom: 10px;
  }
  .grow {
    flex: 1;
  }
  .small {
    font-size: 12px;
  }
  .small-btn {
    width: 24px;
    height: 24px;
  }
  .sec {
    padding-top: 10px;
    margin-top: 10px;
    border-top: 1px solid var(--line);
  }
  .sec:first-of-type {
    margin-top: 0;
  }
  .sec-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 12px;
    font-weight: 700;
    color: var(--fg);
    margin-bottom: 8px;
  }
  .sec-head .muted {
    font-weight: 500;
  }
  .pool-title {
    margin: 4px 0 3px;
    font-weight: 600;
  }
  .acct-row {
    display: grid;
    grid-template-columns: 96px 1fr 34px;
    align-items: center;
    gap: 8px;
    margin-top: 4px;
  }
  .acct-name {
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .acct-meta {
    margin: 1px 0 4px 104px;
  }
  .abar {
    height: 6px;
    border-radius: 3px;
    background: var(--line);
    overflow: hidden;
  }
  .abar span {
    display: block;
    height: 100%;
    background: var(--fg-soft);
  }
  .abar span.hot {
    background: var(--red);
  }
  .warn-note {
    margin: 6px 0 0;
    line-height: 1.4;
    color: var(--amber);
  }
  .agent-rows {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .agent-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    font-size: 12.5px;
  }
  .agent-row > :first-child {
    width: 96px;
    flex: none;
  }
  .agent-row > :last-child:not(:nth-child(2)) {
    margin-left: auto;
  }
  .cap-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
  .cap-col {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .cap-title {
    font-size: 12px;
    font-weight: 650;
    color: var(--fg-soft);
  }
  .cap-col label,
  .sub-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .sub-row {
    margin-top: 8px;
  }
  .cap-col input,
  .sub-row input {
    width: 58px;
    padding: 4px 7px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg);
    color: var(--fg);
    font: inherit;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .hint {
    margin: 8px 0 0;
    line-height: 1.45;
  }
  .link {
    border: 0;
    padding: 0;
    background: none;
    color: var(--fg);
    font: inherit;
    font-weight: 650;
    text-decoration: underline;
    cursor: pointer;
  }
  .subs {
    list-style: none;
    margin: 10px 0 0;
    padding: 8px 0 0;
    border-top: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .subs li {
    display: flex;
    gap: 8px;
    font-size: 12px;
  }
  .subs li.warn {
    color: var(--amber);
  }
  .name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .num {
    font-weight: 650;
    font-variant-numeric: tabular-nums;
  }
  .error {
    margin: 8px 0 0;
    color: var(--red);
  }
</style>
