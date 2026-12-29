<script lang="ts">
  import type { Daemon } from '../api'
  import type { Agent, BudgetPatch, QuotaWindow } from '../types'
  import { fill, level, parsePct, pct, poolName, resetsIn, saveBudget, subOver, tokenCount } from '../usage'
  import Icon from './Icon.svelte'

  // An agent's share of the 5-hour window against its budget, and the
  // budget itself, which can change while the agent works.
  let { api, session, agent, onchange }: { api: Daemon; session: string; agent: Agent; onchange?: (a: Agent) => void } =
    $props()

  let open = $state(false)
  let error = $state('')
  let btnEl: HTMLButtonElement | undefined = $state()
  let popStyle = $state('')

  function placePop() {
    if (!btnEl) return
    const r = btnEl.getBoundingClientRect()
    const w = Math.min(330, window.innerWidth - 24)
    const left = Math.max(12, Math.min(r.right - w, window.innerWidth - w - 12))
    const top = Math.min(r.bottom + 6, Math.max(12, window.innerHeight - 360))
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
  const used = $derived(agent.usage?.share_5h ?? 0)
  const lv = $derived(level(agent))
  const b = $derived(agent.budget)
  // The big bar's scale: the stop, or what was used if it went past it.
  const top = $derived(Math.max(b?.stop_pct || b?.warn_pct || 10, used) * 1.08)
  // A mark past the end of the bar (a warning above the stop) isn't drawn.
  const at = (v: number) => (v > 0 && v <= top ? `${(v / top) * 100}%` : '')
  const subs = $derived((agent.subagents ?? []).filter((s) => s.usage).sort((x, y) => y.usage!.share_5h - x.usage!.share_5h))

  // The account's own 5-hour windows, for this agent's kind: what all its
  // sessions used, in Tofu or not.
  let account = $state<QuotaWindow[]>([])
  const agentKind = $derived(agent.kind)
  $effect(() => {
    if (!open) return
    const kind = agentKind
    api
      .usage()
      .then((r) => (account = r.windows.filter((w) => w.Window === '5h' && (kind === 'claude' ? w.Pool === 'claude' : w.Pool.startsWith('agy')))))
      .catch(() => (account = []))
  })

  async function save(p: BudgetPatch) {
    error = ''
    try {
      await saveBudget(api, session, agent.id, p, onchange)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
  function field(key: 'warn_pct' | 'stop_pct' | 'sub_warn_pct', e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = parsePct(el.value)
    if (v === null) {
      el.value = String(b?.[key] ?? 0)
      return
    }
    if (v !== b?.[key]) save({ [key]: v })
  }
</script>

<div class="wrap">
  <button
    bind:this={btnEl}
    class="chip {lv}"
    title="Its share of your 5-hour window, against its budget"
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    <span class="mini"><span style:width="{fill(used, b) * 100}%"></span></span>
    ≈ {pct(used)}
  </button>

  {#if open}
    <div class="scrim" role="presentation" onclick={() => (open = false)}></div>
    <div class="pop surface" role="dialog" aria-label="Budget" style={popStyle}>
      <header>
        <Icon name="gauge" size={16} />
        <strong>Budget</strong>
        <span class="muted small">of your 5-hour window</span>
        <span class="grow"></span>
        <button class="btn icon small-btn" title="Close" onclick={() => (open = false)}><Icon name="x" size={14} /></button>
      </header>

      <div class="bar {lv}" aria-hidden="true">
        <span class="used" style:width="{(used / top) * 100}%"></span>
        {#if at(b?.warn_pct ?? 0)}<span class="mark warn" style:left={at(b.warn_pct)}></span>{/if}
        {#if at(b?.stop_pct ?? 0)}<span class="mark stop" style:left={at(b.stop_pct)}></span>{/if}
      </div>
      <p class="facts">
        This task: <strong>≈ {pct(used)}</strong> · {pct(agent.usage?.share_week ?? 0)} of the week · {tokenCount(agent.usage?.tokens)} tokens
        {#if b?.stop_pct}<br /><span class="muted">{pct(Math.max(0, b.stop_pct - used))} left before it stops</span>{/if}
      </p>

      {#each account as w (w.Pool)}
        <div class="account">
          <span class="muted small alabel">{account.length > 1 ? poolName[w.Pool] ?? w.Pool : 'Whole account'}</span>
          <span class="abar"><span style:width="{Math.min(100, w.Used)}%" class:hot={w.Used >= 90}></span></span>
          <span class="small num">{Math.round(w.Used)} %</span>
          {#if resetsIn(w)}<span class="muted small">resets {resetsIn(w)}</span>{/if}
        </div>
        {#if w.Used >= 90}
          <p class="muted small warn-note">Almost full: at 100 % the agent stops by itself, whatever its budget.</p>
        {/if}
      {/each}

      <div class="fields">
        <label>Warn me at <input inputmode="decimal" value={b?.warn_pct ?? 0} onchange={(e) => field('warn_pct', e)} /> %</label>
        <label>Stop it at <input inputmode="decimal" value={b?.stop_pct ?? 0} onchange={(e) => field('stop_pct', e)} /> %</label>
        <label
          >Each subagent warns at <input inputmode="decimal" value={b?.sub_warn_pct ?? 0} onchange={(e) => field('sub_warn_pct', e)} /> %</label
        >
      </div>
      <p class="muted small hint">
        0 turns one off. {b?.custom ? 'This agent has its own budget.' : 'These are your defaults (Settings).'}
        {#if b?.custom}<button class="link" onclick={() => save({ default: true })}>Use the defaults</button>{/if}
      </p>

      {#if subs.length}
        <ul class="subs">
          {#each subs.slice(0, 6) as s (s.id)}
            <li class:warn={subOver(s, b)}>
              <span class="name">{s.description || s.type || 'Subagent'}</span>
              <span class="num">≈ {pct(s.usage!.share_5h)}</span>
              <span class="muted num">{tokenCount(s.usage!.tokens)}</span>
            </li>
          {/each}
        </ul>
      {/if}
      {#if error}<p class="error">{error}</p>{/if}
      <p class="muted small hint">
        An estimate: each time the window goes up, the rise is split by tokens among the agents working then, including
        ones outside Tofu.
      </p>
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
    width: 28px;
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
  .warn .mini span,
  .bar.warn .used {
    background: var(--amber);
  }
  .over .mini span,
  .bar.over .used {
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
    width: min(330px, calc(100vw - 24px));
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
  .bar {
    position: relative;
    height: 10px;
    border-radius: 5px;
    background: var(--bg-hover);
  }
  .used {
    display: block;
    height: 100%;
    border-radius: 5px;
    background: var(--ink);
  }
  .mark {
    position: absolute;
    top: -3px;
    bottom: -3px;
    width: 2px;
    margin-left: -1px;
    border-radius: 1px;
  }
  .mark.warn {
    background: var(--amber);
  }
  .mark.stop {
    background: var(--red);
  }
  .account {
    display: grid;
    grid-template-columns: minmax(0, auto) minmax(36px, 1fr) auto auto;
    align-items: center;
    gap: 8px;
    margin: 2px 0 10px;
  }
  .alabel {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .warn-note {
    margin: -4px 0 10px;
    line-height: 1.45;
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
  .num {
    font-variant-numeric: tabular-nums;
  }
  .facts {
    margin: 9px 0 10px;
    line-height: 1.5;
  }
  .fields {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .fields label {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .fields input {
    width: 54px;
    margin-left: auto;
    padding: 4px 7px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg);
    color: var(--fg);
    font: inherit;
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
    font-weight: 700;
    text-decoration: underline;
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
  .bar {
    overflow: visible;
  }
  .error {
    margin: 8px 0 0;
    color: var(--red);
  }
</style>
