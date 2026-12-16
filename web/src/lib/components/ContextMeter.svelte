<script lang="ts">
  import type { Context } from '../types'
  import { contextFill, contextLevel, short } from '../usage'

  // How full a context window is (DESIGN §13.1): "Context ▬ 29% 58k/200k",
  // or on a phone just the bar and the percentage.
  let { c, compact = false }: { c?: Context; compact?: boolean } = $props()

  const f = $derived(contextFill(c))
  const lvl = $derived(contextLevel(c))
  const title = $derived(
    c
      ? `Context: ${short(c.used)} of ${short(c.size)} tokens (${Math.round(f * 100)} %)` +
          (c.guessed ? '\nThe window size is a guess: the agent did not report it.' : '')
      : 'Context: no model call yet',
  )
</script>

<span class="ctx {lvl}" class:compact {title} aria-label={title}>
  {#if !compact}<span class="what">Context</span>{/if}
  <span class="bar"><span class="in" style:width={`${f * 100}%`}></span></span>
  <span class="pct">{c ? `${Math.round(f * 100)}%` : '—'}</span>
  {#if !compact && c}
    <span class="num">{short(c.used)}/{c.guessed ? '~' : ''}{short(c.size)}</span>
  {/if}
</span>

<style>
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
    border-radius: 999px;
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
