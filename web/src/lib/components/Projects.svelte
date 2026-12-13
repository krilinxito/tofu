<script lang="ts">
  import { untrack } from 'svelte'
  import { app } from '../state.svelte'
  import type { Project } from '../types'
  import Files from './Files.svelte'
  import Icon from './Icon.svelte'

  // Projects are folders on each device, versioned (git remote) or not
  // (DESIGN §10.0, §13.1). Clone / new repo come later.

  let { device, project }: { device?: string; project?: string } = $props()

  const devURL = $derived(device ?? app.devices.find((d) => d.online)?.url ?? app.devices[0]?.url)
  const dev = $derived(app.dev(devURL))
  let list = $state<Project[] | null>(null)
  let error = $state('')
  let root = $state('')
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

  const select = (p?: string, d = devURL) => (app.route = { name: 'projects', device: d, project: p })

  async function add() {
    if (!dev || !root.trim()) return
    error = ''
    try {
      const p = await dev.api.addProject(root.trim())
      root = ''
      adding = false
      list = await app.loadProjects(dev, true)
      select(p.id)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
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

<div class="projects" class:narrow={app.narrow} class:picked={!!project}>
  <div class="list-col">
    <header>
      {#if app.narrow}
        <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
          <Icon name="arrow-left" size={18} />
        </button>
      {/if}
      <h2 class="title">Projects</h2>
      <span class="grow"></span>
      <button class="btn icon" title="Add folder" onclick={() => (adding = !adding)}><Icon name="plus" /></button>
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

    {#if adding}
      <form class="add" onsubmit={(e) => (e.preventDefault(), add())}>
        <!-- svelte-ignore a11y_autofocus -->
        <input class="field mono" placeholder="C:\path\to\folder" bind:value={root} autofocus />
        <button class="btn primary" disabled={!root.trim()}>Add</button>
      </form>
    {/if}
    {#if error}<p class="error">{error}</p>{/if}

    <div class="list scroll">
      {#if !list}
        <p class="muted note">{dev?.online === false ? `${dev.name} is unreachable` : 'Loading…'}</p>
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

  {#if dev && project}
    <div class="files-col">
      <Files
        api={dev.api}
        {project}
        layout={app.narrow ? 'stack' : 'split'}
        onclose={app.narrow ? () => select() : undefined}
      />
    </div>
  {:else if !app.narrow}
    <div class="files-col empty muted">Pick a project to browse its files</div>
  {/if}
</div>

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
  .narrow.picked .list-col {
    display: none;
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
  .add {
    display: flex;
    gap: 6px;
    padding: 10px 12px 0;
  }
  .add .btn {
    height: 36px;
  }
  .list {
    flex: 1;
    padding: 6px;
  }
  .row {
    display: flex;
    align-items: center;
    border-radius: var(--r);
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
