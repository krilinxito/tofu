<script lang="ts">
  import { nowDoing } from '../conversation'
  import type { Progress } from '../types'
  import Icon from './Icon.svelte'

  // The goal and the agent's list of steps, always in sight: in a column of
  // its own where there's room, else as a line that opens.
  let { progress, live = false, line = false }: { progress: Progress; live?: boolean; line?: boolean } = $props()

  let open = $state(false)
  const goal = $derived(progress.goal)
  const steps = $derived(progress.steps ?? [])
  const now = $derived(nowDoing(progress))
  const word: Record<string, string> = { met: 'Achieved', failed: 'Couldn’t be achieved' }
</script>

{#if line}
  <div class="strip">
    <button class="line" aria-expanded={open} onclick={() => (open = !open)}>
      {#if steps.length}
        <span class="ring" style:--p={`${(now.done / now.total) * 360}deg`}></span>
        <span class="text">{now.text}</span>
        <span class="count">{now.done}/{now.total}</span>
      {:else if goal}
        <span class="goal-icon {goal.state}"><Icon name="target" size={15} /></span>
        <span class="text">{goal.text}</span>
      {/if}
      <Icon name={open ? 'chevron-down' : 'chevron-right'} size={14} />
    </button>
    {#if open}<div class="sheet scroll">{@render all()}</div>{/if}
  </div>
{:else}
  <div class="column">{@render all()}</div>
{/if}

{#snippet all()}
  {#if goal}
    <section>
      <h3><span class="goal-icon {goal.state}"><Icon name="target" size={15} /></span>{word[goal.state] ?? 'Goal'}</h3>
      <p>{goal.text}</p>
      {#if goal.reason}<p class="reason" title={goal.reason}>{goal.reason}</p>{/if}
    </section>
  {/if}
  {#if steps.length}
    <section>
      {#if !line || goal}<h3>Steps<span class="count">{now.done}/{now.total}</span></h3>{/if}
      <ul>
        {#each steps as s, i (i)}
          <li class={s.state} class:live>
            <span class="mark">{#if s.state === 'completed'}<Icon name="check" size={12} stroke={2.6} />{/if}</span>
            <span>{s.title}</span>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
{/snippet}

<style>
  .strip {
    flex: none;
    border-bottom: 1px solid var(--line);
  }
  .line {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
    max-width: 760px;
    min-height: 38px;
    margin: 0 auto;
    padding: 4px 18px;
    border: 0;
    background: none;
    font-size: 13.5px;
    font-weight: 650;
    color: var(--fg-soft);
    text-align: left;
  }
  .text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .count {
    font-size: 12px;
    font-weight: 600;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .ring {
    flex: none;
    width: 15px;
    height: 15px;
    border-radius: 50%;
    background: conic-gradient(var(--ink) var(--p), var(--line) 0);
    mask: radial-gradient(circle, transparent 4.5px, #000 5px);
  }
  .sheet {
    max-width: 760px;
    max-height: 42vh;
    margin: 0 auto;
    padding: 4px 18px 14px;
  }
  .column {
    padding: 18px 18px 18px 16px;
  }
  section + section {
    margin-top: 18px;
  }
  h3 {
    display: flex;
    align-items: center;
    gap: 7px;
    margin: 0 0 6px;
    font-size: 12.5px;
    font-weight: 700;
    color: var(--muted);
  }
  h3 .count {
    margin-left: auto;
  }
  p {
    margin: 0;
    font-size: 14px;
    overflow-wrap: anywhere;
  }
  .reason {
    margin-top: 4px;
    font-size: 12.5px;
    color: var(--muted);
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    overflow: hidden;
  }
  .goal-icon {
    flex: none;
  }
  .goal-icon.met {
    color: var(--green);
  }
  .goal-icon.failed {
    color: var(--red);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    gap: 9px;
    padding: 4px 0;
    font-size: 13.5px;
    line-height: 1.4;
    color: var(--fg-soft);
    overflow-wrap: anywhere;
  }
  .mark {
    display: grid;
    place-items: center;
    flex: none;
    width: 16px;
    height: 16px;
    margin-top: 1.5px;
    border: 1.5px solid var(--muted);
    border-radius: 50%;
  }
  .completed {
    color: var(--muted);
  }
  .completed .mark {
    border-color: transparent;
    background: var(--bg-active);
    color: var(--fg-soft);
  }
  .in_progress {
    font-weight: 700;
    color: var(--fg);
  }
  .in_progress .mark {
    border-width: 4.5px;
    border-color: var(--ink);
  }
  .in_progress.live .mark {
    border-color: var(--blue);
  }
</style>
