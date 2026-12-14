<script lang="ts">
  import { ago } from '../sessions'
  import type { Subagent } from '../types'
  import Dot from './Dot.svelte'

  let { subs }: { subs: Subagent[] } = $props()

  const label = (s: Subagent) => s.description || s.type || 'Subagent'
  // Running first; finished ones stay a while, dimmed.
  const shown = $derived([...subs.filter((s) => !s.ended_at), ...subs.filter((s) => s.ended_at).reverse()])
</script>

{#if shown.length}
  <div class="subs" aria-label="Subagents">
    {#each shown as s (s.id)}
      <span class="sub" class:done={!!s.ended_at} title={`${s.type ? `${s.type}: ` : ''}${label(s)}${s.ended_at ? ` (done, ${ago(s.ended_at)})` : ''}`}>
        <Dot state={s.ended_at ? 'ended' : 'working'} />
        <span class="text">{label(s)}</span>
      </span>
    {/each}
  </div>
{/if}

<style>
  .subs {
    display: flex;
    gap: 14px;
    flex: none;
    padding: 5px 14px;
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
  }
  .done {
    color: var(--muted);
  }
  .text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
