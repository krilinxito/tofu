<script lang="ts">
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import Loading from './Loading.svelte'
  import { untrack } from 'svelte'
  import { app } from '../state.svelte'
  import type { Project } from '../types'
  import Board from './Board.svelte'
  import Files from './Files.svelte'
  import Icon from './Icon.svelte'
  import ProjectDialog from './ProjectDialog.svelte'

  // Projects are folders on each device, versioned (git remote) or not
  // (DESIGN §10.0, §13.1). Clone / new repo come later.

  let { device, project, board = false }: { device?: string; project?: string; board?: boolean } = $props()

  const devURL = $derived(device ?? app.devices.find((d) => d.online)?.url ?? app.devices[0]?.url)
  const dev = $derived(app.dev(devURL))
  let list = $state<Project[] | null>(null)
  let error = $state('')
  let adding = $state(false)

  $effect(() => {
    const d = dev
    list = null
    error = ''
    if (!d) return
    untrack(() => app.loadProjects(d, true))
      .then((ps) => dev === d && (list = ps))
      .catch((e) => (error = e.message))
  })

  const select = (p?: string, d = devURL, b = false) => (app.route = { name: 'projects', device: d, project: p, board: b || undefined })
  const proj = $derived(list?.find((p) => p.id === project))

  async function added(p: Project) {
    adding = false
    if (dev) list = await app.loadProjects(dev, true)
    select(p.id)
  }

  async function remove(p: Project) {
    if (!dev || !confirm(`Remove ${p.name} from Tofu? The folder itself is not touched.`)) return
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
      <button class="btn icon" title="New project" onclick={() => (adding = true)} disabled={!dev || dev.online === false}>
        <Icon name="plus" />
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
        {#each list as p (p.id)}
          <div class="row" class:sel={p.id === project}>
            <button class="pick" onclick={() => select(p.id)}>
              <Icon name={p.vcs ? 'git-branch' : 'folder'} size={16} />
              <span class="main">
                <span>{p.name}</span>
                <span class="muted mono small">{p.remote || p.root}</span>
              </span>
            </button>
            {#if p.source === 'api'}
              <button class="btn icon danger rm" title="Remove from Tofu" onclick={() => remove(p)}>
                <Icon name="trash-2" size={15} />
              </button>
            {/if}
          </div>
        {/each}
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
        <div class="tabs">
          <button class:sel={!board} onclick={() => select(project)}><Icon name="folder" size={15} /> Files</button>
          <button class:sel={board} onclick={() => select(project, devURL, true)}><Icon name="square-kanban" size={15} /> Board</button>
        </div>
      </div>
      <div class="view">
        {#if board}
          {#if proj}<Board {dev} project={proj} />{/if}
        {:else}
          <Files api={dev.api} {project} layout={app.narrow ? 'stack' : 'split'} />
        {/if}
      </div>
    </div>
  {:else if !app.narrow}
    <div class="files-col empty muted">Pick a project to browse its files</div>
  {/if}
</div>

{#if adding && dev}
  <ProjectDialog {dev} onclose={() => (adding = false)} ondone={added} />
{/if}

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
    padding: 4px 12px;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--fg-soft);
  }
  .devs button.sel {
    background: var(--bg-active);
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
  .rm {
    opacity: 0;
  }
  .row:hover .rm {
    opacity: 1;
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
    padding-left: 6px;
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
    border-radius: 999px;
    background: var(--bg-hover);
    flex: none;
  }
  .views .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 12px;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
  }
  .views .tabs button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 var(--stroke) var(--ink);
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
