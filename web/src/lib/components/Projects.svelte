<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import Loading from './Loading.svelte'
  import { untrack } from 'svelte'
  import { app } from '../state.svelte'
  import type { Project } from '../types'
  import Board from './Board.svelte'
  import DiffViewer from './DiffViewer.svelte'
  import Files from './Files.svelte'
  import Icon from './Icon.svelte'
  import ProjectDialog from './ProjectDialog.svelte'
  import ProjectSessions from './ProjectSessions.svelte'
  import TransferDialog from './TransferDialog.svelte'
  import type { ProjectTab } from '../route'

  // Projects are folders on each device, versioned (git remote) or not
  // (DESIGN §10.0, §13.1), each with its sessions, files and board. Archived
  // ones are put away at the bottom. Clone / new repo come later.

  let { device, project, tab }: { device?: string; project?: string; tab?: ProjectTab } = $props()
  const board = $derived(tab === 'board')

  const devURL = $derived(device ?? app.devices.find((d) => d.online)?.url ?? app.devices[0]?.url)
  const dev = $derived(app.dev(devURL))
  let list = $state<Project[] | null>(null)
  let error = $state('')
  let adding = $state(false)
  let transferring = $state<Project | null>(null)

  $effect(() => {
    const d = dev
    const online = d?.online
    void app.wake
    list = null
    error = ''
    if (!d || online === false) return
    untrack(() => app.loadProjects(d, true))
      .then((ps) => {
        if (dev === d) list = ps
      })
      .catch((e) => {
        if (dev === d) error = e instanceof Error ? e.message : String(e)
      })
  })

  const select = (p?: string, d = devURL, t?: ProjectTab) => (app.route = { name: 'projects', device: d, project: p, tab: t })
  const proj = $derived(list?.find((p) => p.id === project))
  const shelf = $derived((list ?? []).filter((p) => !p.archived))
  const archived = $derived((list ?? []).filter((p) => p.archived))
  let showArchived = $state(false)
  const live = (p: Project) => dev?.sessions.filter((s) => s.project === p.id && !s.ended_at).length ?? 0

  async function archive(p: Project, on: boolean) {
    if (!dev) return
    error = ''
    try {
      await dev.api.archiveProject(p.id, on)
      list = await app.loadProjects(dev, true)
      app.notify(on ? `${p.name} archived` : `${p.name} is back`, on ? 'sleepy' : 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function added(p: Project) {
    adding = false
    if (dev) list = await app.loadProjects(dev, true)
    select(p.id)
  }

  async function remove(p: Project) {
    if (!dev) return
    const ok = await dialog.confirm({
      title: `Remove ${p.name} from Tofu?`,
      body: 'Its session history goes too. The folder itself is not touched.',
      ok: 'Remove',
      danger: true,
    })
    if (!ok) return
    try {
      await dev.api.removeProject(p.id)
      list = await app.loadProjects(dev, true)
      if (project === p.id) select()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
</script>

<div class="projects" class:narrow={app.narrow} class:picked={!!project} class:wide={board && !!project}>
  <div class="list-col" style:width={app.narrow ? undefined : widths.css('projects')}>
    <header>
      {#if app.narrow}
        <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
          <Icon name="arrow-left" size={18} />
        </button>
      {/if}
      <h2 class="title">Projects</h2>
      <span class="grow"></span>
      <button class="btn" title="Add a folder as a project" onclick={() => (adding = true)} disabled={!dev || dev.online === false}>
        <Icon name="plus" size={14} />Add
      </button>
    </header>

    {#if app.devices.length > 1}
      <div class="devs">
        {#each app.devices as d (d.url)}
          <button class:sel={d.url === devURL} disabled={d.online === false} onclick={() => select(undefined, d.url)}>
            {d.name || d.url}
          </button>
        {/each}
      </div>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}

    <div class="list scroll">
      {#if !list}
        {#if dev?.online === false}<p class="muted note">{dev.name} is unreachable</p>{:else}<Loading />{/if}
      {:else}
        {#each shelf as p (p.id)}
          {@render row(p)}
        {/each}
        {#if archived.length}
          <button class="archived label" aria-expanded={showArchived} onclick={() => (showArchived = !showArchived)}>
            <Icon name={showArchived ? 'chevron-down' : 'chevron-right'} size={12} /> Archived · {archived.length}
          </button>
          {#if showArchived}
            {#each archived as p (p.id)}
              {@render row(p)}
            {/each}
          {/if}
        {/if}
      {/if}
    </div>
  </div>

  {#if !app.narrow}<Resizer name="projects" panel="before" min={220} max={560} />{/if}
  {#if dev && project}
    <div class="files-col">
      <div class="views">
        {#if app.narrow || board}
          <button class="btn icon" title="Back to projects" onclick={() => select()}><Icon name="arrow-left" size={17} /></button>
        {/if}
        <span class="name">{proj?.name ?? project}</span>
        {#if proj?.archived}<span class="tag muted">Archived</span>{/if}
        <div class="tabs">
          <button class:sel={!tab} onclick={() => select(project)}><Icon name="message-circle" size={15} /> Sessions</button>
          <button class:sel={tab === 'files'} onclick={() => select(project, devURL, 'files')}><Icon name="folder" size={15} /> Files</button>
          {#if proj?.vcs === 'git'}
            <button class:sel={tab === 'diff'} onclick={() => select(project, devURL, 'diff')}><Icon name="git-merge" size={15} /> Diff</button>
          {/if}
          <button class:sel={board} onclick={() => select(project, devURL, 'board')}><Icon name="square-kanban" size={15} /> Board</button>
        </div>
        {#if proj}
          <button class="btn" title="Send it to another device or save it as a file" onclick={() => (transferring = proj)}>
            <Icon name="share-2" size={14} />Share
          </button>
        {/if}
      </div>
      <div class="view">
        {#if board}
          {#if proj}<Board {dev} project={proj} />{/if}
        {:else if tab === 'files'}
          <Files api={dev.api} {project} layout={app.narrow ? 'stack' : 'split'} />
        {:else if tab === 'diff'}
          <DiffViewer api={dev.api} {project} />
        {:else if proj}
          <ProjectSessions {dev} project={proj} />
        {/if}
      </div>
    </div>
  {:else if !app.narrow}
    <div class="files-col empty muted">Pick a project</div>
  {/if}
</div>

{#if adding && dev}
  <ProjectDialog {dev} onclose={() => (adding = false)} ondone={added} />
{/if}
{#if transferring && dev}
  <TransferDialog
    sourceDev={dev}
    project={transferring}
    onclose={() => (transferring = null)}
    ontransferred={(targetDev, newProj) => {
      transferring = null
      select(newProj.id, targetDev.url)
    }}
  />
{/if}

{#snippet row(p: Project)}
  {@const n = live(p)}
  <div class="row" class:sel={p.id === project} class:put-away={p.archived}>
    <button class="pick" onclick={() => select(p.id)}>
      <Icon name={p.vcs ? 'git-branch' : 'folder'} size={16} />
      <span class="main">
        <span>{p.name}</span>
        <span class="muted mono small">{p.remote || p.root}</span>
      </span>
      {#if n}<span class="count" title="Running sessions">{n}</span>{/if}
    </button>
    {#if p.archived}
      <button class="btn icon act" title="Bring back" onclick={() => archive(p, false)}><Icon name="archive-restore" size={15} /></button>
    {:else}
      <button class="btn icon act" title="Archive" onclick={() => archive(p, true)}><Icon name="archive" size={15} /></button>
    {/if}
    {#if p.source === 'api'}
      <button class="btn icon danger act" title="Remove from Tofu" onclick={() => remove(p)}>
        <Icon name="trash-2" size={15} />
      </button>
    {/if}
  </div>
{/snippet}

<style>
  .projects {
    display: flex;
    height: 100%;
    min-width: 0;
  }
  .list-col {
    width: 320px;
    flex: none;
    display: flex;
    flex-direction: column;
    border-right: 1px solid var(--line);
  }
  .narrow .list-col {
    width: 100%;
    border: 0;
  }
  .narrow.picked .list-col,
  .wide .list-col {
    display: none;
  }
  .wide .views {
    padding-left: 6px;
  }
  header {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 52px;
    padding: 0 10px 0 16px;
    border-bottom: 1px solid var(--line);
  }
  h2 {
    margin: 0;
    font-size: 17px;
  }
  .grow {
    flex: 1;
  }
  .devs {
    display: flex;
    gap: 4px;
    padding: 8px 12px 0;
  }
  .devs button {
    padding: 4px 10px;
    border: 1px solid transparent;
    border-radius: 5px;
    background: none;
    color: var(--fg-soft);
  }
  .devs button.sel {
    border-color: var(--line-strong, var(--line));
    border-bottom: 2px solid var(--ink);
    background: var(--bg-raise);
    color: var(--fg);
  }
  .list {
    flex: 1;
    padding: 6px;
  }
  .row {
    display: flex;
    align-items: center;
    border-radius: 12px;
  }
  .row:hover {
    background: var(--bg-hover);
  }
  .row.sel {
    background: var(--bg-active);
  }
  .pick {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 8px 10px;
    border: 0;
    background: none;
    text-align: left;
  }
  .main {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .small {
    font-size: 11.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .act {
    opacity: 0;
  }
  .row:hover .act,
  .act:focus-visible {
    opacity: 1;
  }
  @media (hover: none) {
    .act {
      opacity: 1;
    }
  }
  .put-away .main {
    color: var(--fg-soft);
  }
  .count {
    margin-left: auto;
    min-width: 18px;
    padding: 0 5px;
    border-radius: 3px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    font-size: 11px;
    text-align: center;
    color: var(--fg-soft);
  }
  .archived {
    display: flex;
    align-items: center;
    gap: 4px;
    margin: 14px 0 4px;
    padding: 2px 10px;
    border: 0;
    background: none;
  }
  .tag {
    font-size: 12px;
    font-weight: 700;
  }
  .files-col {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .views {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 52px;
    padding: 0 12px 0 16px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .narrow .views {
    height: auto;
    min-height: 52px;
    flex-wrap: wrap;
    padding: 6px 8px;
    gap: 6px;
  }
  .narrow .views .name {
    flex: 1;
  }
  .narrow .views .tabs {
    order: 3;
    width: 100%;
    margin-left: 0;
    overflow-x: auto;
    justify-content: space-between;
  }
  .narrow .views .tabs button {
    flex: 1;
    justify-content: center;
    padding: 5px 8px;
    font-size: 13px;
    white-space: nowrap;
  }
  .name {
    font-weight: 750;
    font-size: 16px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .views .tabs {
    display: inline-flex;
    gap: 2px;
    margin-left: auto;
    padding: 3px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .views .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 10px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
  }
  .views .tabs button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 1px var(--ink);
  }
  .view {
    flex: 1;
    min-height: 0;
  }
  .empty {
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 13px;
  }
  .note {
    margin: 8px 10px;
    font-size: 13px;
  }
  .error {
    margin: 8px 16px 0;
    font-size: 13px;
    color: var(--red);
  }
</style>
