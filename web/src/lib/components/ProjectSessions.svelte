<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { sortSessions } from '../sessions'
  import type { Project } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import SessionRow from './SessionRow.svelte'

  // A project's sessions (DESIGN §13.1): what runs now, then its history to
  // pick up again, a page at a time.
  let { dev, project }: { dev: Dev; project: Project } = $props()

  const PAGE = 20
  let shown = $state(PAGE)
  const parts = $derived(sortSessions(dev.sessions.filter((s) => s.project === project.id)))
</script>

<div class="sessions scroll">
  <div class="top">
    <button class="btn primary" onclick={() => app.newSession({ device: dev.url, project: project.id })}>
      <Icon name="plus" size={15} /> New session
    </button>
  </div>

  {#if !parts.live.length && !parts.history.length}
    <div class="none">
      <Cat mood="coding" size={96} />
      <p class="muted">No sessions in {project.name} yet</p>
    </div>
  {/if}

  {#if parts.live.length}
    <p class="label">Running · {parts.live.length}</p>
    {#each parts.live as s (s.id)}<SessionRow {s} />{/each}
  {/if}

  {#if parts.history.length}
    <p class="label">History · {parts.history.length}</p>
    {#each parts.history.slice(0, shown) as s (s.id)}<SessionRow {s} />{/each}
    {#if parts.history.length > shown}
      <button class="more" onclick={() => (shown += PAGE)}>Show {Math.min(PAGE, parts.history.length - shown)} more</button>
    {/if}
  {/if}
</div>

<style>
  .sessions {
    height: 100%;
    padding: 12px 16px 24px;
    max-width: 760px;
  }
  .top {
    display: flex;
    margin-bottom: 8px;
  }
  .top .btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .label {
    margin: 16px 10px 4px;
  }
  .none {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
    padding: 48px 0;
  }
  .none p {
    margin: 0;
  }
  .more {
    margin: 6px 10px;
    padding: 4px 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
    font-size: 13px;
  }
  .more:hover {
    color: var(--fg);
  }
</style>
