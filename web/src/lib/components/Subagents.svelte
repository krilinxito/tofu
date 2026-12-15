<script lang="ts">
  import { ago } from '../sessions'
  import type { Budget, Subagent } from '../types'
  import { pct, subOver, tokenCount } from '../usage'
  import Dot from './Dot.svelte'

  let { subs, open, onopen, budget }: { subs: Subagent[]; open?: string; onopen: (id: string) => void; budget?: Budget } =
    $props()

  const label = (s: Subagent) => s.description || s.type || 'Subagent'
  // Running first; finished ones stay a while, dimmed.
  const shown = $derived([...subs.filter((s) => !s.ended_at), ...subs.filter((s) => s.ended_at).reverse()])
</script>

{#if shown.length}
  <div class="subs" aria-label="Subagents">
    {#each shown as s (s.id)}
      {@const over = subOver(s, budget)}
      <button
        class="sub"
        class:done={!!s.ended_at}
        class:open={open === s.id}
        class:over
        onclick={() => onopen(s.id)}
        title={`${s.type ? `${s.type}: ` : ''}${label(s)}${s.ended_at ? ` (done, ${ago(s.ended_at)})` : ''}${s.usage ? ` · ≈ ${pct(s.usage.share_5h)} of the 5-hour window, ${tokenCount(s.usage.tokens)} tokens` : ''}${over ? ' · past the warning for each subagent' : ''}`}
      >
        <Dot state={s.ended_at ? 'ended' : 'working'} />
        <span class="text">{label(s)}</span>
        {#if s.usage && s.usage.share_5h >= 0.05}<span class="share">≈ {pct(s.usage.share_5h)}</span>{/if}
      </button>
    {/each}
  </div>
{/if}

<style>
  .subs {
    display: flex;
    gap: 2px;
    flex: none;
    padding: 3px 6px;
    overflow-x: auto;
    scrollbar-width: none;
    font-size: 12px;
    color: var(--fg-soft);
    background: var(--term-bg);
    border-bottom: 1px solid var(--line);
  }
  .sub {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    max-width: 220px;
    padding: 3px 9px;
    border: 0;
    border-radius: 999px;
    background: none;
    font-weight: 600;
  }
  .sub:hover,
  .open {
    background: var(--bg-hover);
  }
  .done {
    color: var(--muted);
  }
  .share {
    flex: none;
    font-weight: 650;
    color: var(--muted);
  }
  .over,
  .over .share {
    color: var(--amber);
  }
  .text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
