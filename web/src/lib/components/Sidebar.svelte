<script lang="ts">
  import { bucketInboxSessions, type SidebarMode } from '../inboxSidebar'
  import { widths } from '../widths.svelte'
  import { app } from '../state.svelte'
  import { inApp } from '../native'
  import { collectInbox } from '../relay'
  import { groupByProject } from '../sessions'
  import { homeMood } from '../mood'
  import Cat from './Cat.svelte'
  import DeviceResources from './DeviceResources.svelte'
  import Icon from './Icon.svelte'
  import Logo from './Logo.svelte'
  import SessionRow from './SessionRow.svelte'

  // Inbox-first Sidebar (default) with instant Inbox | Projects toggle (ADR 0039).
  let mode = $state<SidebarMode>(localStorage.getItem('tofu.sidebar.mode') === 'projects' ? 'projects' : 'inbox')
  let idleOpen = $state(localStorage.getItem('tofu.sidebar.idle') !== 'closed')
  let workingOpen = $state(localStorage.getItem('tofu.sidebar.working') !== 'closed')
  let snoozedOpen = $state(localStorage.getItem('tofu.sidebar.snoozed') === 'open')
  let settledOpen = $state(localStorage.getItem('tofu.sidebar.settled') === 'open')

  function setMode(next: SidebarMode) {
    mode = next
    localStorage.setItem('tofu.sidebar.mode', next)
  }
  function toggleIdle() {
    idleOpen = !idleOpen
    localStorage.setItem('tofu.sidebar.idle', idleOpen ? 'open' : 'closed')
  }
  function toggleWorking() {
    workingOpen = !workingOpen
    localStorage.setItem('tofu.sidebar.working', workingOpen ? 'open' : 'closed')
  }
  function toggleSnoozed() {
    snoozedOpen = !snoozedOpen
    localStorage.setItem('tofu.sidebar.snoozed', snoozedOpen ? 'open' : 'closed')
  }
  function toggleSettled() {
    settledOpen = !settledOpen
    localStorage.setItem('tofu.sidebar.settled', settledOpen ? 'open' : 'closed')
  }

  // Auto-wake tick so snoozed sessions resurface automatically when due.
  let nowSec = $state(Math.floor(Date.now() / 1000))
  $effect(() => {
    const t = window.setInterval(() => {
      if (!document.hidden) nowSec = Math.floor(Date.now() / 1000)
    }, 15_000)
    return () => clearInterval(t)
  })

  const multi = $derived(app.devices.length > 1)
  const projects = $derived(app.devices.flatMap((d) => (d.projects ?? []).map((p) => ({ device: d.url, ...p }))))
  const running = $derived(groupByProject(app.sessions.live, projects).filter((g) => g.sessions.length))
  // Archived projects are put away: their history doesn't show here.
  const put = $derived(new Set(projects.filter((p) => p.archived).map((p) => `${p.device} ${p.id}`)))
  const history = $derived(app.sessions.history.filter((s) => !put.has(`${s.device} ${s.project}`)))
  const buckets = $derived(bucketInboxSessions(app.sessions.live, nowSec))
  const settledTotal = $derived(buckets.settled.length + history.length)

  const PAGE = 15
  let shown = $state(PAGE)
  // Project names come from each device's project list.
  $effect(() => {
    for (const d of app.devices) if (d.online && !d.projects) app.loadProjects(d).catch(() => {})
  })
  const viewing = $derived(app.route.name === 'session' && !!app.session(app.route.device, app.route.id))
  const m = $derived(homeMood({ devices: app.devices, live: app.sessions.live, viewing }))
  const inboxCount = $derived(collectInbox(app.devices, nowSec).length)
  const deviceName = (url: string) => app.dev(url)?.name ?? ''
</script>

<nav class="side" style:width={widths.css('side')}>
  <header class:compact={inApp && !app.narrow}>
    {#if inApp && !app.narrow}
      <button class="brand compact" onclick={() => (app.route = { name: 'home' })} title="Home">
        <span class="heading">Sessions</span>
      </button>
    {:else}
      <button class="brand" onclick={() => (app.route = { name: 'home' })} title="Tofu">
        <Logo size={34} />
        <span class="wordmark">tofu</span>
      </button>
    {/if}
    <div class="head-acts">
      <button class="btn icon" title="Find a session or project (Ctrl+K)" aria-label="Search" onclick={() => (app.switcher = true)}>
        <Icon name="search" size={16} />
      </button>
      <button class="btn new" title="Start a new session" onclick={() => app.newSession()}>
        <Icon name="plus" size={14} />New
      </button>
    </div>
  </header>

  {#if !app.narrow}
    <button
      class="mascot"
      onclick={() => (app.route = m.open ? { name: 'session', ...m.open } : { name: 'home' })}
      title={m.line || 'Home'}
    >
      <Cat mood={m.mood} size={68} />
      {#if m.line}<span class="muted small">{m.line}</span>{/if}
    </button>
  {/if}

  {#if multi}
    <div class="devices">
      {#each app.devices as d (d.url)}
        <div class="dev-item">
          <span class="device" class:off={d.online === false} title={d.online === false ? d.error : d.url}>
            <span class="led"></span>{d.name || 'device'}
          </span>
          <DeviceResources dev={d} compact showWol />
        </div>
      {/each}
    </div>
  {:else if app.devices[0]?.online !== false && app.devices[0]}
    <div class="single-res">
      <DeviceResources dev={app.devices[0]} compact />
    </div>
  {/if}

  {#if app.narrow}
    <button class="mood" onclick={() => (app.route = m.open ? { name: 'session', ...m.open } : { name: 'studio' })}>
      <Cat mood={m.mood} size={64} />
      <span>{m.line || 'Start something new'}</span>
    </button>
  {/if}

  <div class="mode-bar" role="tablist" aria-label="Sidebar view">
    <button type="button" role="tab" aria-selected={mode === 'inbox'} class:sel={mode === 'inbox'} onclick={() => setMode('inbox')}>
      <span>Sessions</span>
      {#if buckets.needsYou.length > 0}<span class="mcount">{buckets.needsYou.length}</span>{/if}
    </button>
    <button type="button" role="tab" aria-selected={mode === 'projects'} class:sel={mode === 'projects'} onclick={() => setMode('projects')}>
      <span>By project</span>
    </button>
  </div>

  <div class="list scroll">
    {#if mode === 'inbox'}
      {#if buckets.pinned.length}
        <div class="bucket-head">
          <span>Pinned</span>
          <span class="bcount">{buckets.pinned.length}</span>
        </div>
        {#each buckets.pinned as s (s.device + s.id)}
          <SessionRow {s} project device={multi} triage />
        {/each}
      {/if}

      {#if buckets.needsYou.length}
        <div class="bucket-head needs">
          <span>Needs you</span>
          <span class="bcount">{buckets.needsYou.length}</span>
        </div>
        {#each buckets.needsYou as s (s.device + s.id)}
          <SessionRow {s} project device={multi} triage />
        {/each}
      {:else if !buckets.pinned.length && !buckets.working.length && !buckets.idle.length && !buckets.snoozed.length}
        {#if !app.narrow && m.line !== 'Nothing running'}<p class="empty muted">Inbox is clear</p>{/if}
      {/if}

      {#if buckets.working.length}
        <button type="button" class="bucket-toggle" aria-expanded={workingOpen} onclick={toggleWorking}>
          <Icon name={workingOpen ? 'chevron-down' : 'chevron-right'} size={13} />
          <span>Working</span>
          <span class="bcount">{buckets.working.length}</span>
        </button>
        {#if workingOpen}
          {#each buckets.working as s (s.device + s.id)}
            <SessionRow {s} project device={multi} triage />
          {/each}
        {/if}
      {/if}

      {#if buckets.idle.length}
        <button type="button" class="bucket-toggle" aria-expanded={idleOpen} onclick={toggleIdle}>
          <Icon name={idleOpen ? 'chevron-down' : 'chevron-right'} size={13} />
          <span>Idle</span>
          <span class="bcount">{buckets.idle.length}</span>
        </button>
        {#if idleOpen}
          {#each buckets.idle as s (s.device + s.id)}
            <SessionRow {s} project device={multi} triage />
          {/each}
        {/if}
      {/if}

      {#if buckets.snoozed.length}
        <button type="button" class="bucket-toggle" aria-expanded={snoozedOpen} onclick={toggleSnoozed}>
          <Icon name={snoozedOpen ? 'chevron-down' : 'chevron-right'} size={13} />
          <span>Snoozed</span>
          <span class="bcount">{buckets.snoozed.length}</span>
        </button>
        {#if snoozedOpen}
          {#each buckets.snoozed as s (s.device + s.id)}
            <SessionRow {s} project device={multi} showWake triage />
          {/each}
        {/if}
      {/if}

      {#if settledTotal > 0}
        <button type="button" class="bucket-toggle settled-toggle" aria-expanded={settledOpen} onclick={toggleSettled}>
          <Icon name={settledOpen ? 'chevron-down' : 'chevron-right'} size={13} />
          <span>Done &amp; history</span>
          <span class="bcount">{settledTotal}</span>
        </button>
        {#if settledOpen}
          {#each buckets.settled as s (s.device + s.id)}
            <SessionRow {s} project device={multi} triage />
          {/each}
          {#each history.slice(0, shown) as s (s.device + s.id)}
            <SessionRow {s} project device={multi} />
          {/each}
          {#if history.length > shown}
            <button class="more muted" onclick={() => (shown += PAGE)}>Show {Math.min(PAGE, history.length - shown)} more</button>
          {/if}
        {/if}
      {/if}
    {:else}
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
        {#each g.sessions as s (s.device + s.id)}<SessionRow {s} triage />{/each}
      {:else}
        {#if !app.narrow && m.line !== 'Nothing running'}<p class="empty muted">No active sessions</p>{/if}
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
    {/if}
  </div>

  <footer>
    <div class="foot-nav">
      {#if app.narrow}
        <button class="foot-item" onclick={() => (app.route = { name: 'studio' })}>
          <Icon name="sun" size={14} /><span>Studio</span>
        </button>
      {/if}
      <button
        class="foot-item"
        class:on={app.route.name === 'projects'}
        onclick={() => (app.route = { name: 'projects' })}
      >
        <Icon name="folder" size={14} /><span>Projects</span>
      </button>
      <button
        class="foot-item"
        class:on={app.route.name === 'inbox'}
        onclick={() => (app.route = { name: 'inbox' })}
      >
        <Icon name="inbox" size={14} /><span>Inbox</span>
        {#if inboxCount > 0}<span class="foot-count">{inboxCount > 9 ? '9+' : inboxCount}</span>{/if}
      </button>
      <button
        class="foot-item"
        class:on={app.route.name === 'automation'}
        onclick={() => (app.route = { name: 'automation' })}
      >
        <Icon name="clock" size={14} /><span>Schedules</span>
      </button>
      <button
        class="foot-item"
        class:on={app.route.name === 'usage'}
        onclick={() => (app.route = { name: 'usage' })}
      >
        <Icon name="gauge" size={14} /><span>Usage</span>
      </button>
      <button
        class="foot-item"
        class:on={app.route.name === 'extensions'}
        onclick={() => (app.route = { name: 'extensions' })}
      >
        <Icon name="puzzle" size={14} /><span>Extensions</span>
      </button>
      <button
        class="foot-item"
        class:on={app.route.name === 'guide'}
        onclick={() => (app.route = { name: 'guide' })}
      >
        <Icon name="book-open" size={14} /><span>Guide</span>
      </button>
      <button
        class="foot-item"
        class:on={app.route.name === 'settings'}
        onclick={() => (app.route = { name: 'settings' })}
      >
        <Icon name="settings" size={14} /><span>Settings</span>
      </button>
      {#if app.pinEnabled}
        <button class="foot-item" onclick={() => app.lock()}>
          <Icon name="lock" size={14} /><span>Lock</span>
        </button>
      {/if}
    </div>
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
  header.compact {
    padding: 8px 10px 4px 14px;
  }
  .head-acts {
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .btn.new {
    width: auto;
    height: 28px;
    padding: 0 10px 0 8px;
    gap: 4px;
    font-size: 12.5px;
    font-weight: 700;
    border: 1px solid var(--line);
    background: var(--bg-raise);
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 9px;
    border: 0;
    background: none;
    padding: 2px;
  }
  .heading {
    font-size: 13px;
    font-weight: 750;
    color: var(--fg-soft);
  }
  .brand.compact:hover .heading {
    color: var(--fg);
  }
  .mascot {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 2px;
    margin: 0 10px 4px;
    padding: 4px 8px 6px;
    border: 0;
    border-radius: 12px;
    background: none;
    text-align: center;
  }
  .mascot:hover {
    background: var(--bg-hover);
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
    border-radius: 1.5px;
    background: var(--green);
    flex: none;
  }
  .device.off {
    color: var(--muted);
  }
  .device.off .led {
    background: transparent;
    border: 1.5px solid var(--muted);
    opacity: 0.7;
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
  .mode-bar {
    display: grid;
    grid-template-columns: 1fr 1fr;
    margin: 2px 10px 6px;
    border-bottom: 1px solid var(--line);
  }
  .mode-bar button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    height: 30px;
    border: 0;
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
    background: none;
    color: var(--muted);
    font-size: 12.5px;
    font-weight: 650;
  }
  .mode-bar button:hover {
    color: var(--fg);
  }
  .mode-bar button.sel {
    color: var(--fg);
    border-bottom-color: var(--ink);
  }
  .mcount {
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    color: var(--amber);
    font-weight: 750;
  }
  .list {
    flex: 1;
    padding: 4px 6px;
  }
  .bucket-head,
  .bucket-toggle {
    display: flex;
    align-items: center;
    gap: 5px;
    width: 100%;
    margin-top: 12px;
    padding: 4px 10px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--muted);
    font-size: 12px;
    font-weight: 650;
    text-align: left;
  }
  .bucket-head:first-child,
  .bucket-toggle:first-child {
    margin-top: 2px;
  }
  .bucket-head.needs {
    color: var(--fg-soft);
  }
  .bucket-toggle:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .settled-toggle {
    margin-top: 16px;
    padding-top: 8px;
    border-top: 1px solid var(--line);
    border-radius: 0;
  }
  .bcount {
    margin-left: auto;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .empty {
    padding: 10px;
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
    padding: 8px;
    padding-bottom: max(8px, env(safe-area-inset-bottom));
    border-top: 1px solid var(--line);
    min-width: 0;
  }
  .foot-nav {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 2px 4px;
  }
  .foot-item {
    display: flex;
    align-items: center;
    gap: 7px;
    height: 30px;
    padding: 0 8px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 600;
    text-align: left;
    min-width: 0;
  }
  .foot-item:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .foot-item.on {
    color: var(--fg);
    background: var(--bg-hover);
  }
  .foot-item span:not(.foot-count) {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .foot-count {
    margin-left: auto;
    font-size: 11px;
    font-weight: 750;
    font-variant-numeric: tabular-nums;
    color: var(--amber);
  }
  .dev-item {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .single-res {
    display: flex;
    justify-content: center;
    padding: 0 10px 6px;
  }
</style>
