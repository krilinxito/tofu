<script lang="ts">
  import { app } from '../state.svelte'
  import { ago, kindLabel, liveAgents, sessionTitle, sessionWaitingLabel, summarizeAgents, type DeviceSession } from '../sessions'
  import AgentIcon from './AgentIcon.svelte'
  import Dot from './Dot.svelte'

  // One session in a list (sidebar, a project's sessions): title, its agents,
  // and where it is when the list doesn't say.
  let { s, project = false, device = false }: { s: DeviceSession; project?: boolean; device?: boolean } = $props()

  const active = $derived(app.route.name === 'session' && app.route.device === s.device && app.route.id === s.id)
  const where = $derived([project ? s.project : '', device ? (app.dev(s.device)?.name ?? '') : ''].filter(Boolean).join(' · '))
  const away = $derived(!s.ended_at && app.dev(s.device)?.online === false)
  const kinds = $derived(
    summarizeAgents(s.ended_at ? s.agents.filter((a) => a.kind !== 'shell') : liveAgents(s), away),
  )
  const open = () => (app.route = { name: 'session', device: s.device, id: s.id })
</script>

<button class="row" class:active class:ended={!!s.ended_at} onclick={open}>
  <Dot state={s.state} attention={s.agents.some((a) => a.attention)} waiting={sessionWaitingLabel(s)} {away} />
  <span class="main">
    <span class="name">{sessionTitle(s)}</span>
    <span class="meta">
      {#each kinds as g (g.kind)}
        <span
          class="kind"
          class:busy={g.busy}
          title={g.count > 1 ? `${kindLabel[g.kind] ?? g.kind} ×${g.count}` : (kindLabel[g.kind] ?? g.kind)}
        >
          <AgentIcon kind={g.kind} size={13} busy={g.busy} />
          {#if g.count > 1}<span class="kcnt mono">×{g.count}</span>{/if}
        </span>
      {/each}
      {#if where}<span class="where muted">{where}</span>{/if}
    </span>
  </span>
  <span class="age muted">{ago(s.ended_at ?? s.updated_at)}</span>
</button>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px 10px;
    border: 0;
    border-radius: 12px;
    background: none;
    text-align: left;
  }
  .row:hover {
    background: var(--bg-hover);
  }
  .row.active {
    background: var(--bg-active);
  }
  .row.ended .name {
    color: var(--fg-soft);
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .name {
    font-weight: 650;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
  }
  .kind {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex: none;
    color: var(--fg-soft);
  }
  .kcnt {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--muted);
    letter-spacing: -0.02em;
  }
  .kind.busy {
    color: var(--blue);
  }
  .kind.busy .kcnt {
    color: var(--blue);
  }
  .where {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .age {
    font-size: 11.5px;
    align-self: flex-start;
    padding-top: 1px;
  }
</style>
