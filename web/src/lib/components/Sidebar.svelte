<script lang="ts">
  import { widths } from '../widths.svelte'
  import { app } from '../state.svelte'
  import { groupByProject } from '../sessions'
  import { homeMood } from '../mood'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import Logo from './Logo.svelte'
  import SessionRow from './SessionRow.svelte'

  // Running sessions by project, then the history to pick up again, a page at
  // a time (DESIGN §13.1). Projects themselves live in the Projects view.
  const multi = $derived(app.devices.length > 1)
  const projects = $derived(app.devices.flatMap((d) => (d.projects ?? []).map((p) => ({ device: d.url, ...p }))))
  const running = $derived(groupByProject(app.sessions.live, projects).filter((g) => g.sessions.length))
  // Archived projects are put away: their history doesn't show here.
  const put = $derived(new Set(projects.filter((p) => p.archived).map((p) => `${p.device} ${p.id}`)))
  const history = $derived(app.sessions.history.filter((s) => !put.has(`${s.device} ${s.project}`)))
  const PAGE = 15
  let shown = $state(PAGE)
  // Project names come from each device's project list.
  $effect(() => {
    for (const d of app.devices) if (d.online && !d.projects) app.loadProjects(d).catch(() => {})
  })
  const m = $derived(homeMood({ devices: app.devices, live: app.sessions.live }))
  const deviceName = (url: string) => app.dev(url)?.name ?? ''
</script>

<nav class="side" style:width={widths.css('side')}>
  <header>
    <button class="brand" onclick={() => (app.route = { name: 'home' })} title="Tofu">
      <Logo size={34} />
      <span class="wordmark">tofu</span>
    </button>
    <button class="btn icon" title="New session" onclick={() => app.newSession()}>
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
    {#each running as g (g.key)}
      <div class="project">
        <button class="pname" title={`Open ${g.name}`} onclick={() => (app.route = { name: 'projects', device: g.device, project: g.project })}>
          <Icon name="folder" size={13} />
          <span>{g.name}</span>
          {#if multi}<span class="muted small">{deviceName(g.device)}</span>{/if}
        </button>
        <button
          class="new-in"
          title={`New session in ${g.name}`}
          aria-label={`New session in ${g.name}`}
          onclick={() => app.newSession({ device: g.device, project: g.project })}
        >
          <Icon name="plus" size={14} />
        </button>
      </div>
      {#each g.sessions as s (s.device + s.id)}<SessionRow {s} />{/each}
    {:else}
      {#if !app.narrow}<p class="empty muted">Nothing running</p>{/if}
    {/each}

    {#if history.length}
      <p class="section label">History</p>
      {#each history.slice(0, shown) as s (s.device + s.id)}
        <SessionRow {s} project device={multi} />
      {/each}
      {#if history.length > shown}
        <button class="more muted" onclick={() => (shown += PAGE)}>Show {Math.min(PAGE, history.length - shown)} more</button>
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
  .empty {
    padding: 8px 10px;
    margin: 0;
    font-size: 13px;
  }
  .section {
    margin: 16px 0 4px;
    padding: 0 10px;
  }
  .project {
    display: flex;
    align-items: center;
    margin-top: 10px;
    border-radius: 10px;
  }
  .project:first-child {
    margin-top: 2px;
  }
  .pname {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 10px;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 750;
    text-align: left;
  }
  .pname span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pname:hover {
    color: var(--fg);
  }
  .small {
    font-size: 11.5px;
    font-weight: 600;
  }
  .new-in {
    display: grid;
    place-items: center;
    flex: none;
    width: 24px;
    height: 24px;
    margin-right: 4px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--muted);
    opacity: 0;
  }
  .project:hover .new-in,
  .new-in:focus-visible {
    opacity: 1;
  }
  .new-in:hover {
    background: var(--bg-active);
    color: var(--fg);
  }
  @media (hover: none), (max-width: 760px) {
    .new-in {
      opacity: 1;
    }
  }
  .more {
    padding: 4px 10px 6px;
    border: 0;
    background: none;
    font-size: 12.5px;
    font-weight: 650;
  }
  .more:hover {
    color: var(--fg);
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
