<script lang="ts">
  import { widths } from '../widths.svelte'
  import { app } from '../state.svelte'
  import { ago, groupByProject, kindShort, liveAgents, recentSessions, sessionTitle, type DeviceSession, type ProjectGroup } from '../sessions'
  import { homeMood } from '../mood'
  import Cat from './Cat.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'
  import Logo from './Logo.svelte'

  const multi = $derived(app.devices.length > 1)
  const all = $derived([...app.sessions.live, ...app.sessions.history])
  // The last sessions touched, then every project with its sessions (DESIGN §13.1).
  const recent = $derived(recentSessions(all))
  const groups = $derived(
    groupByProject(
      all,
      app.devices.flatMap((d) => (d.projects ?? []).map((p) => ({ device: d.url, id: p.id, name: p.name }))),
    ),
  )
  // Project names come from each device's project list.
  $effect(() => {
    for (const d of app.devices) if (d.online && !d.projects) app.loadProjects(d).catch(() => {})
  })

  // Which projects are open: what the user chose, else open while something runs.
  const FOLDS = 'tofu.folds'
  let folds = $state<Record<string, boolean>>(loadFolds())
  function loadFolds(): Record<string, boolean> {
    try {
      const o = JSON.parse(localStorage.getItem(FOLDS) ?? '{}')
      return o && typeof o === 'object' && !Array.isArray(o) ? o : {}
    } catch {
      return {}
    }
  }
  const isOpenGroup = (g: ProjectGroup) =>
    folds[g.key] ?? (g.live > 0 || g.sessions.some((x) => isOpen(x)))
  function fold(g: ProjectGroup) {
    folds[g.key] = !isOpenGroup(g)
    try {
      localStorage.setItem(FOLDS, JSON.stringify(folds))
    } catch {
      // kept until the page reloads
    }
  }
  const SHOWN = 5 // sessions per project before "more"
  let more = $state<Record<string, boolean>>({})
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
    {#if recent.length}
      <p class="section label">Recent</p>
      {#each recent as s (s.device + s.id)}
        {@render row(s, true)}
      {/each}
    {:else if !app.narrow}
      <p class="empty muted">No sessions yet</p>
    {/if}

    {#if groups.length}
      <p class="section label">Projects</p>
      {#each groups as g (g.key)}
        {@const open = isOpenGroup(g)}
        <div class="project-row">
          <button class="project" class:empty-project={!g.sessions.length} aria-expanded={open} onclick={() => fold(g)}>
            <Icon name={open ? 'chevron-down' : 'chevron-right'} size={12} />
            <Icon name="folder" size={14} />
            <span class="pname">{g.name}</span>
            {#if multi}<span class="muted small">{deviceName(g.device)}</span>{/if}
            <span class="grow"></span>
            {#if g.attention}<Dot state="needs_input" attention />{/if}
            {#if g.live}<span class="count" title="Live sessions">{g.live}</span>{/if}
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
        {#if open}
          <div class="children">
            {#each more[g.key] ? g.sessions : g.sessions.slice(0, SHOWN) as s (s.device + s.id)}
              {@render row(s, false)}
            {:else}
              <p class="none muted">No sessions</p>
            {/each}
            {#if g.sessions.length > SHOWN}
              <button class="more muted" onclick={() => (more[g.key] = !more[g.key])}>
                {more[g.key] ? 'Show less' : `Show ${g.sessions.length - SHOWN} more`}
              </button>
            {/if}
          </div>
        {/if}
      {/each}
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

{#snippet row(s: DeviceSession, withProject: boolean)}
  <button class="row" class:active={isOpen(s)} class:ended={!!s.ended_at} onclick={() => open(s)}>
    <Dot state={s.state} attention={s.agents.some((a) => a.attention)} />
    <span class="main">
      <span class="name">{sessionTitle(s)}</span>
      <span class="meta">
        {#each liveAgents(s) as a (a.id)}<span class="kind" class:busy={a.state === 'working'}>{kindShort[a.kind] ?? a.kind}</span>{/each}
        <span class="muted">{[withProject ? s.project : '', multi ? deviceName(s.device) : ''].filter(Boolean).join(' · ')}</span>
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
  .section {
    margin: 12px 0 4px;
    padding: 0 10px;
  }
  .section:first-child {
    margin-top: 4px;
  }
  .project {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    padding: 6px 10px;
    border: 0;
    border-radius: 10px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
    font-size: 13.5px;
    text-align: left;
  }
  .project-row {
    position: relative;
    display: flex;
    align-items: center;
    border-radius: 10px;
  }
  .project-row:hover {
    background: var(--bg-hover);
  }
  .project-row .project {
    flex: 1;
    min-width: 0;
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
  .project-row:hover .new-in,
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
  .project.empty-project {
    color: var(--muted);
  }
  .pname {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .small {
    font-size: 11.5px;
    font-weight: 600;
  }
  .count {
    min-width: 18px;
    padding: 0 5px;
    border-radius: 999px;
    background: var(--bg-active);
    font-size: 11px;
    text-align: center;
    color: var(--fg-soft);
  }
  .children {
    padding-left: 14px;
  }
  .none {
    margin: 0;
    padding: 4px 10px 6px;
    font-size: 12.5px;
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
