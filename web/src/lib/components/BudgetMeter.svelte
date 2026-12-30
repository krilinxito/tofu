<script lang="ts">
  import type { Daemon } from '../api'
  import type { Agent, BudgetPatch, QuotaWindow } from '../types'
  import {
    chipLabel,
    amount,
    article,
    compactPct,
    level,
    nextStop,
    parsePct,
    parseTokens,
    parseUsd,
    poolName,
    reportsQuota,
    resetsIn,
    saveBudget,
    short,
    splitWindow,
    shortWindow,
    subOver,
    tightest,
    tokenCount,
    usd,
    windowName,
  } from '../usage'
  import { kindLabel, since } from '../sessions'
  import Icon from './Icon.svelte'

  // What is left of the subscription, who used it, and when this agent stops
  // (DESIGN §18, ADR 0043, ADR 0048).
  let { api, session, agent, compact = false, onchange }: { api: Daemon; session: string; agent: Agent; compact?: boolean; onchange?: (a: Agent) => void } =
    $props()

  let open = $state(false)
  let error = $state('')
  let btnEl: HTMLButtonElement | undefined = $state()
  let popEl: HTMLDivElement | undefined = $state()
  let popStyle = $state('')

  function placePop() {
    if (!btnEl) return
    const r = btnEl.getBoundingClientRect()
    const w = Math.min(352, window.innerWidth - 24)
    const left = Math.max(12, Math.min(r.right - w, window.innerWidth - w - 12))
    const top = Math.min(r.bottom + 6, Math.max(12, window.innerHeight - (popEl?.offsetHeight ?? 440) - 12))
    popStyle = `top:${Math.round(top)}px;left:${Math.round(left)}px;width:${Math.round(w)}px;`
  }

  $effect(() => {
    if (!open) return
    placePop()
    const sync = () => placePop()
    window.addEventListener('resize', sync)
    window.addEventListener('scroll', sync, true)
    // It grows as its readings arrive: keep all of it on the screen.
    const grown = new ResizeObserver(sync)
    if (popEl) grown.observe(popEl)
    return () => {
      grown.disconnect()
      window.removeEventListener('resize', sync)
      window.removeEventListener('scroll', sync, true)
    }
  })

  const lv = $derived(level(agent))
  const b = $derived(agent.budget)
  const known = $derived(reportsQuota(agent))
  const subs = $derived((agent.subagents ?? []).filter((s) => s.usage).sort((x, y) => y.usage!.share_5h - x.usage!.share_5h))

  // The account's windows for this agent's provider, read while it is open.
  let windows = $state<QuotaWindow[]>([])
  const agentPool = $derived(agent.account?.pool ?? '')
  $effect(() => {
    if (!open || !agentPool) return
    void agent.account?.used_5h // read again when the account moved
    const pool = agentPool
    let live = true
    api
      .usage()
      .then((r) => live && (windows = r.windows.filter((w) => w.Pool === pool)))
      .catch(() => live && (windows = []))
    return () => {
      live = false
    }
  })
  const five = $derived(windows.find((w) => w.Window === '5h'))
  const week = $derived(windows.find((w) => w.Window === 'week'))
  // Some plans have only one of the two windows (Codex's free one: a day).
  const hasFive = $derived(!!five || !week)
  const hasWeek = $derived(!!week || !five)
  const span = $derived(shortWindow(agent.account))
  const weekSpan = $derived(windowName(week ?? { Window: 'week' }))
  const cap = (s: string) => s[0].toUpperCase() + s.slice(1)
  const next = $derived(nextStop(agent))
  const parts = $derived(five ? splitWindow(five, agent.usage?.share_5h ?? 0, agent.account?.session_5h) : null)

  function weekResetLabel(w: QuotaWindow): string {
    if (!w.Resets) return ''
    const now = Date.now() / 1000
    const diff = w.Resets - now
    if (diff <= 0) return ''
    if (diff >= 24 * 3600) {
      const day = new Date(w.Resets * 1000).toLocaleDateString(undefined, { weekday: 'short' })
      return `renews ${day}`
    }
    const rel = resetsIn(w, now)
    return rel ? `renews ${rel}` : ''
  }

  async function save(p: BudgetPatch) {
    error = ''
    try {
      await saveBudget(api, session, agent.id, p, onchange)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  type BudgetKey = 'warn_pct' | 'stop_pct' | 'week_warn_pct' | 'week_stop_pct' | 'sub_warn_pct' | 'account_stop_pct' | 'session_stop_pct' | 'account_week_stop_pct'
  // Limits in tokens and dollars, for providers without quota (ADR 0051).
  function total(key: 'stop_tokens' | 'stop_usd', e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = key === 'stop_tokens' ? parseTokens(el.value) : parseUsd(el.value)
    const current = b?.[key] ?? 0
    if (v === null) el.value = current ? String(current) : ''
    else if (v !== current) save({ [key]: v })
  }

  function field(key: BudgetKey, e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = el.value.trim() ? parsePct(el.value) : 0
    const current = b?.[key] ?? 0
    if (v === null) {
      el.value = String(current || '')
      return
    }
    if (v !== current) save({ [key]: v })
  }
</script>

<div class="wrap">
  <button
    bind:this={btnEl}
    class="chip {lv}"
    title={known ? "What is left of your subscription, and when this agent stops" : "What this agent used, and when it stops"}
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    {#if known && agent.account}<span class="what">Quota</span>{/if}
    {#if agent.account && !compact}<span class="mini"><span style:width="{Math.min(100, tightest(agent)?.used ?? 0)}%"></span></span>{/if}
    <span class="num">{chipLabel(agent)}</span>
  </button>

  {#if open}
    <div class="scrim" role="presentation" onclick={() => (open = false)}></div>
    <div bind:this={popEl} class="pop surface" role="dialog" aria-label="Usage and limits" style={popStyle}>
      <header>
        <Icon name="gauge" size={16} />
        <strong>Usage and limits</strong>
        <span class="grow"></span>
        <button class="btn icon small-btn" title="Close" onclick={() => (open = false)}><Icon name="x" size={14} /></button>
      </header>

      {#snippet limit(label: string, key: BudgetKey)}
        <label class="limit">
          <span>{label}</span>
          <span class="in"><input inputmode="decimal" placeholder="off" value={b?.[key] || ''} onchange={(e) => field(key, e)} /> %</span>
        </label>
      {/snippet}
      {#snippet mark(at: number | undefined)}
        {#if at}
          {@const x = Math.min(100, at)}
          <span class="mark" style:left="{x}%"></span>
          <span class="mark-label muted" style:left="{Math.min(84, Math.max(14, x))}%">stops at {compactPct(at)}</span>
        {/if}
      {/snippet}

      {#if !known}
        <section class="sec">
          <div class="row"><span>Tokens used</span><strong>{tokenCount(agent.usage?.tokens)}</strong></div>
          {#if agent.kind === 'opencode'}
            <div class="row"><span>Cost it reports</span><strong>{usd(agent.cost_usd ?? 0)}</strong></div>
          {/if}
          <div class="sec-head"><span>Stop this agent when</span></div>
          {#if next}
            <p class="next small" class:over={next.used >= next.at}>
              {next.used >= next.at ? 'Stopped' : 'Next stop'}: {next.of}, {amount(next.key, next.used)} of {amount(next.key, next.at)}.
            </p>
          {/if}
          <label class="limit">
            <span>it used this many tokens</span>
            <span class="in"><input class="wide" placeholder="off" title="For example 200k or 1.5M" value={b?.stop_tokens ? short(b.stop_tokens) : ''} onchange={(e) => total('stop_tokens', e)} /></span>
          </label>
          {#if agent.kind === 'opencode'}
            <label class="limit">
              <span>it cost this much</span>
              <span class="in">$ <input class="wide" inputmode="decimal" placeholder="off" value={b?.stop_usd || ''} onchange={(e) => total('stop_usd', e)} /></span>
            </label>
          {/if}
          <p class="muted small hint">
            Empty = off. {kindLabel[agent.kind] ?? agent.kind} doesn't say how much of a plan is left, and tells its use at the end of each turn: a limit
            stops it then, not in the middle.
          </p>
        </section>
      {:else}
        <section class="sec">
          {#if five && parts}
            <div class="sec-head">
              <span>Your {poolName[five.Pool] ?? five.Pool} account</span>
              <span class="muted small plain">last change {since(five.at)}</span>
            </div>
            <div class="row">
              <span>{cap(span)}</span>
              <span><strong>{Math.round(parts.left)}% left</strong>{#if resetsIn(five)}<span class="muted">, renews {resetsIn(five)}</span>{/if}</span>
            </div>
            <div class="track" class:marked={!!b?.account_stop_pct}>
              <div class="stack">
                <span class="mine" style:width="{parts.mine}%"></span>
                <span class="team" style:width="{parts.session}%"></span>
                <span class="others" style:width="{parts.others}%"></span>
                <span class="rest" style:width="{parts.rest}%"></span>
              </div>
              {@render mark(b?.account_stop_pct)}
            </div>
            <ul class="who">
              <li><i class="mine"></i><span>This agent</span><span class="num">≈ {compactPct(parts.mine)}</span></li>
              {#if parts.session > 0}
                <li><i class="team"></i><span>The rest of this session</span><span class="num">≈ {compactPct(parts.session)}</span></li>
              {/if}
              <li><i class="others"></i><span>Other sessions in Tofu</span><span class="num">≈ {compactPct(parts.others)}</span></li>
              <li><i class="rest"></i><span>Outside Tofu or unknown</span><span class="num">≈ {compactPct(parts.rest)}</span></li>
            </ul>
          {:else if !week}
            <p class="muted hint">What is left appears once the agent reports it.</p>
          {/if}
        </section>

        {#if week}
          <section class="week">
            <div class="row">
              <span>{cap(weekSpan)}</span>
              <span>
                <strong>{Math.max(0, 100 - Math.round(week.Used))}% left</strong>{#if weekResetLabel(week)}<span class="muted">, {weekResetLabel(week)}</span>{/if}
              </span>
            </div>
            <div class="track" class:marked={!!b?.account_week_stop_pct}>
              <div class="stack"><span class="rest" style:width="{Math.min(100, week.Used)}%"></span></div>
              {@render mark(b?.account_week_stop_pct)}
            </div>
          </section>
        {/if}

        <section class="sec">
          <div class="sec-head">
            <span>Stop when</span>
            {#if b?.custom}
              <button class="link small" onclick={() => save({ default: true })}>Use defaults</button>
            {/if}
          </div>
          {#if next}
            <p class="next small" class:over={next.used >= next.at}>
              {#if next.used >= next.at}
                Stopped: {next.of} reached {compactPct(next.at)}.
              {:else}
                Next stop: {next.of}, {compactPct(next.used)} of {compactPct(next.at)} used.
              {/if}
            </p>
          {/if}
          <h4>This agent <span class="muted">used ≈ {compactPct(agent.usage?.share_5h ?? 0)}</span></h4>
          {#if hasFive}{@render limit(`uses this much of ${article(span)}`, 'stop_pct')}{/if}
          {#if hasWeek}{@render limit(`uses this much of ${article(weekSpan)}`, 'week_stop_pct')}{/if}
          {#if hasFive}
            <h4>This session, all agents <span class="muted">used ≈ {compactPct(agent.account?.session_5h ?? 0)}</span></h4>
            {@render limit(`uses this much of ${article(span)}`, 'session_stop_pct')}
          {/if}
          <h4>The whole account <span class="muted">anyone, also outside Tofu</span></h4>
          {#if hasFive}{@render limit(`${article(span)} ${/^\d/.test(span) ? 'reach' : 'reaches'} (this agent stops)`, 'account_stop_pct')}{/if}
          {#if hasWeek}{@render limit(`${article(weekSpan)} ${/^\d/.test(weekSpan) ? 'reach' : 'reaches'} (this session stops)`, 'account_week_stop_pct')}{/if}
          <details>
            <summary class="muted small">Warn me earlier</summary>
            {#if hasFive}{@render limit(`its share of ${article(span)} is at`, 'warn_pct')}{/if}
            {#if hasWeek}{@render limit(`its share of ${article(weekSpan)} is at`, 'week_warn_pct')}{/if}
            {#if hasFive && agent.kind !== 'codex'}{@render limit(`a subagent's share of ${article(span)} is at`, 'sub_warn_pct')}{/if}
          </details>
          <p class="muted small hint">Empty = off. ≈ is an estimate. This agent used {tokenCount(agent.usage?.tokens)} tokens.</p>
        </section>
      {/if}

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
  .row {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: 10px;
  }
  .track {
    position: relative;
    margin: 7px 0 10px;
  }
  .track.marked {
    margin-bottom: 26px;
  }
  .stack {
    display: flex;
    height: 12px;
    border-radius: 4px;
    background: var(--line);
    overflow: hidden;
  }
  .mine {
    background: var(--blue);
  }
  .team {
    background: color-mix(in srgb, var(--blue) 45%, transparent);
  }
  .others {
    background: var(--green);
  }
  .week {
    margin-top: 14px;
  }
  .plain {
    font-weight: 400;
  }
  .next {
    margin: 0 0 4px;
    line-height: 1.4;
  }
  .next.over {
    color: var(--red);
  }
  h4 {
    margin: 12px 0 0;
    font-size: 12.5px;
    font-weight: 700;
  }
  h4 .muted {
    font-weight: 400;
    margin-left: 4px;
  }
  .rest {
    background: color-mix(in srgb, var(--fg-soft) 55%, transparent);
  }
  .mark {
    position: absolute;
    top: -3px;
    height: 18px;
    border-left: 2px solid var(--fg);
  }
  .mark-label {
    position: absolute;
    top: 17px;
    transform: translateX(-50%);
    font-size: 11.5px;
    white-space: nowrap;
  }
  .who {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12.5px;
  }
  .who li {
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .who i {
    width: 9px;
    height: 9px;
    border-radius: 2px;
  }
  .who .num {
    margin-left: auto;
  }
  .limit {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-top: 6px;
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .limit .in {
    white-space: nowrap;
  }
  .limit input {
    width: 54px;
    padding: 4px 7px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg);
    color: var(--fg);
    font: inherit;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .limit input.wide {
    width: 84px;
  }
  details {
    margin-top: 9px;
  }
  summary {
    cursor: pointer;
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
