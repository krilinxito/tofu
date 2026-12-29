<script lang="ts">
  import type { Context } from '../types'
  import { contextFill, contextLevel, short } from '../usage'
  import Icon from './Icon.svelte'

  // How full a context window is (DESIGN §13.1): "Context ▬ 29% 58k/200k",
  // or on a phone just the bar and the percentage. With onclear it opens to
  // a "Clear context" button (clear.ts); clearable says whether it can now.
  let {
    c,
    compact = false,
    onclear,
    clearable = false,
  }: { c?: Context; compact?: boolean; onclear?: () => void; clearable?: boolean } = $props()

  let open = $state(false)
  let btnEl: HTMLButtonElement | undefined = $state()
  let popStyle = $state('')

  function placePop() {
    if (!btnEl) return
    const r = btnEl.getBoundingClientRect()
    const w = Math.min(290, window.innerWidth - 24)
    const left = Math.max(12, Math.min(r.right - w, window.innerWidth - w - 12))
    const top = Math.min(r.bottom + 6, Math.max(12, window.innerHeight - 220))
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
  const f = $derived(contextFill(c))
  const lvl = $derived(contextLevel(c))
  const title = $derived(
    c
      ? `Context: ${short(c.used)} of ${short(c.size)} tokens (${Math.round(f * 100)} %)` +
          (c.guessed ? '\nThe window size is a guess: the agent did not report it.' : '')
      : 'Context: no model call yet',
  )
</script>

{#snippet meter()}
  {#if !compact}<span class="what">Context</span>{/if}
  <span class="bar"><span class="in" style:width={`${f * 100}%`}></span></span>
  <span class="pct">{c ? `${Math.round(f * 100)}%` : '—'}</span>
  {#if !compact && c}
    <span class="num">{short(c.used)}/{c.guessed ? '~' : ''}{short(c.size)}</span>
  {/if}
{/snippet}

{#if onclear}
  <span class="wrap">
    <button bind:this={btnEl} class="ctx btn-ctx {lvl}" class:compact {title} aria-label={title} aria-expanded={open} onclick={() => (open = !open)}>
      {@render meter()}
    </button>
    {#if open}
      <div class="scrim" role="presentation" onclick={() => (open = false)}></div>
      <div class="pop surface" role="dialog" aria-label="Context" style={popStyle}>
        <p>{title}</p>
        <button
          class="btn danger-btn"
          disabled={!clearable}
          onclick={() => {
            open = false
            onclear()
          }}><Icon name="eraser" size={14} />Clear context</button
        >
        <p class="muted small">
          {clearable ? 'Starts a new, empty conversation.' : 'Only between its turns: wait until it is idle.'}
          Subagents can’t be cleared one by one: their context lives inside this agent.
        </p>
      </div>
    {/if}
  </span>
{:else}
  <span class="ctx {lvl}" class:compact {title} aria-label={title}>{@render meter()}</span>
{/if}

<style>
  .wrap {
    position: relative;
    display: inline-flex;
  }
  .btn-ctx {
    border: 0;
    background: none;
    padding: 2px 4px;
    border-radius: 8px;
    cursor: pointer;
  }
  .btn-ctx:hover {
    background: var(--bg-hover);
  }
  .scrim {
    position: fixed;
    inset: 0;
    z-index: calc(var(--z-popover, 110) - 1);
  }
  .pop {
    position: fixed;
    z-index: var(--z-popover, 110);
    display: flex;
    flex-direction: column;
    gap: 8px;
    width: min(290px, calc(100vw - 24px));
    padding: 12px 14px;
    border-radius: 10px;
    font-size: 13px;
    color: var(--fg);
    white-space: normal;
  }
  .pop p {
    margin: 0;
    white-space: pre-line;
  }
  .small {
    font-size: 11.5px;
  }
  .danger-btn {
    align-self: flex-start;
    color: var(--red);
  }
  .ctx {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    font-size: 11.5px;
    font-weight: 650;
    color: var(--muted);
    white-space: nowrap;
  }
  .bar {
    width: 44px;
    height: 5px;
    border-radius: 3px;
    background: var(--bg-active);
    overflow: hidden;
  }
  .compact .bar {
    width: 32px;
  }
  .in {
    display: block;
    height: 100%;
    border-radius: inherit;
    background: var(--fg-soft);
    transition: width 0.3s ease;
  }
  .warn .in {
    background: var(--amber);
  }
  .over .in {
    background: var(--red);
  }
  .over .num {
    color: var(--red);
  }
  .num,
  .pct {
    font-variant-numeric: tabular-nums;
  }
  .what,
  .pct {
    color: var(--fg-soft);
  }
  .warn .pct {
    color: var(--amber);
  }
  .over .pct {
    color: var(--red);
  }
</style>
