<script lang="ts">
  import { widths } from '../widths.svelte'
  import { app } from '../state.svelte'
  import { ago, kindShort, liveAgents, sessionTitle, type DeviceSession } from '../sessions'
  import { homeMood } from '../mood'
  import Cat from './Cat.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'
  import Logo from './Logo.svelte'

  let showHistory = $state(false)
  const multi = $derived(app.devices.length > 1)
  const m = $derived(homeMood({ devices: app.devices, live: app.sessions.live }))

  function open(s: DeviceSession) {
    app.route = { name: 'session', device: s.device, id: s.id }
  }
  const isOpen = (s: DeviceSession) =>
    app.route.name === 'session' && app.route.device === s.device && app.route.id === s.id
  const deviceName = (url: string) => app.dev(url)?.name ?? ''
</script>

<nav class="side" style:width={widths.css('side')}>
  <header>
    <button class="brand" onclick={() => (app.route = { name: 'home' })} title="Tofu">
      <Logo size={34} />
      <span class="wordmark">tofu</span>
    </button>
    <button class="btn icon" title="New session" onclick={() => (app.sheet = 'new')}>
      <Icon name="plus" size={18} />
    </button>
  </header>

  {#if multi}
    <div class="devices">
      {#each app.devices as d (d.url)}
        <span class="device" class:off={d.online === false} title={d.online === false ? d.error : d.url}>
          <span class="led"></span>{d.name || 'device'}
        </span>
      {/each}
    </div>
  {/if}

  {#if app.narrow}
    <button class="mood" onclick={() => m.open && (app.route = { name: 'session', ...m.open })}>
      <Cat mood={m.mood} size={64} />
      <span>{m.line}</span>
    </button>
  {/if}

  <div class="list scroll">
    {#each app.sessions.live as s (s.device + s.id)}
      {@render row(s)}
    {:else}
      {#if !app.narrow}<p class="empty muted">No live sessions</p>{/if}
    {/each}

    {#if app.sessions.history.length}
      <button class="history label" onclick={() => (showHistory = !showHistory)}>
        <Icon name={showHistory ? 'chevron-down' : 'chevron-right'} size={12} />
        History · {app.sessions.history.length}
      </button>
      {#if showHistory}
        {#each app.sessions.history as s (s.device + s.id)}
          {@render row(s)}
        {/each}
      {/if}
    {/if}
  </div>

  <footer>
    <button
      class="btn"
      class:on={app.route.name === 'projects'}
      onclick={() => (app.route = { name: 'projects' })}
    >
      <Icon name="folder" /> Projects
    </button>
    <span class="grow"></span>
    <button
      class="btn icon"
      title="Usage"
      class:on={app.route.name === 'usage'}
      onclick={() => (app.route = { name: 'usage' })}
    >
      <Icon name="gauge" />
    </button>
    <button
      class="btn icon"
      title="Extensions"
      class:on={app.route.name === 'extensions'}
      onclick={() => (app.route = { name: 'extensions' })}
    >
      <Icon name="puzzle" />
    </button>
    <button
      class="btn icon"
      title="Settings"
      class:on={app.route.name === 'settings'}
      onclick={() => (app.route = { name: 'settings' })}
    >
      <Icon name="settings" />
    </button>
  </footer>
</nav>

{#snippet row(s: DeviceSession)}
  <button class="row" class:active={isOpen(s)} class:ended={!!s.ended_at} onclick={() => open(s)}>
    <Dot state={s.state} attention={s.agents.some((a) => a.attention)} />
    <span class="main">
      <span class="name">{sessionTitle(s)}</span>
      <span class="meta">
        {#each liveAgents(s) as a (a.id)}<span class="kind" class:busy={a.state === 'working'}>{kindShort[a.kind] ?? a.kind}</span>{/each}
        <span class="muted">{s.project}{multi ? ` · ${deviceName(s.device)}` : ''}</span>
      </span>
    </span>
    <span class="age muted">{ago(s.ended_at ?? s.updated_at)}</span>
  </button>
{/snippet}

<style>
  .side {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg-side);
    border-right: 1px solid var(--line);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 10px 8px 12px;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 9px;
    border: 0;
    background: none;
    padding: 2px;
  }
  .wordmark {
    font-size: 22px;
    font-weight: 850;
    letter-spacing: -0.02em;
  }
  .devices {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 12px;
    padding: 0 14px 8px;
    font-size: 12px;
    color: var(--fg-soft);
  }
  .device {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .led {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--green);
  }
  .device.off {
    color: var(--muted);
  }
  .device.off .led {
    background: var(--muted);
    opacity: 0.5;
  }
  .mood {
    display: flex;
    align-items: center;
    gap: 12px;
    margin: 0 10px 6px;
    padding: 6px 12px 6px 6px;
    border: 0;
    border-radius: 16px;
    background: none;
    font-size: 15px;
    font-weight: 700;
    color: var(--fg-soft);
    text-align: left;
  }
  .list {
    flex: 1;
    padding: 4px 6px;
  }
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
    gap: 6px;
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
  }
  .kind {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--fg-soft);
  }
  .kind.busy {
    color: var(--blue);
  }
  .age {
    font-size: 11.5px;
    align-self: flex-start;
    padding-top: 1px;
  }
  .empty {
    padding: 8px 10px;
    margin: 0;
    font-size: 13px;
  }
  .history {
    display: flex;
    align-items: center;
    gap: 4px;
    margin: 14px 0 4px;
    padding: 2px 8px;
    border: 0;
    background: none;
  }
  footer {
    display: flex;
    align-items: center;
    padding: 8px;
    border-top: 1px solid var(--line);
  }
  .grow {
    flex: 1;
  }
  .on {
    color: var(--fg);
    background: var(--bg-hover);
  }
</style>
