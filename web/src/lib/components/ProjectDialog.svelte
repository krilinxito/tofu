<script lang="ts">
  import { untrack } from 'svelte'
  import { startFolder } from '../folders'
  import { app, type Dev } from '../state.svelte'
  import type { DirListing, Project } from '../types'
  import FolderBrowser from './FolderBrowser.svelte'
  import Icon from './Icon.svelte'

  // New project (a fresh folder, optionally a git repo) or an existing folder
  // as a project, on one device. Folders are picked inside that device's
  // home folder (ADR 0006); any path can still be pasted.
  let {
    dev,
    mode = $bindable('new'),
    onclose,
    ondone,
  }: { dev: Dev; mode?: 'new' | 'existing'; onclose: () => void; ondone: (p: Project) => void } = $props()

  let listing = $state<DirListing | null>(null)
  let name = $state('')
  let git = $state(true)
  let pasted = $state('')
  let busy = $state(false)
  let error = $state('')

  const projects = $derived(dev.projects ?? [])
  const known = $derived(projects.map((p) => p.root.toLowerCase()))
  const sep = $derived(dev.info?.os === 'windows' ? '\\' : '/')

  // Open the picker next to the newest project (e.g. C:\Users\you\code).
  let startRel = $state<string | null>(null)
  $effect(() => {
    const api = dev.api
    api
      .dirs('')
      .then((l) => (startRel = startFolder(untrack(() => projects), l.home)))
      .catch(() => (startRel = ''))
  })

  const target = $derived(listing && name.trim() ? `${listing.abs}${sep}${name.trim()}` : '')

  async function run(f: () => Promise<Project>) {
    busy = true
    error = ''
    try {
      const p = await f()
      app.notify(mode === 'new' ? `Created ${p.name}` : `Added ${p.name}`, 'happy')
      ondone(p)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
  const create = () => listing && run(() => dev.api.createProject(listing!.abs, name.trim(), git))
  const addCurrent = () => listing && run(() => dev.api.addProject(listing!.abs))
  const addPasted = () => run(() => dev.api.addProject(pasted.trim()))

  function onkey(e: KeyboardEvent) {
    if (e.key === 'Escape') onclose()
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet surface" role="dialog" aria-label="Project">
  <header>
    <div class="tabs">
      <button class:sel={mode === 'new'} onclick={() => (mode = 'new')}>New project</button>
      <button class:sel={mode === 'existing'} onclick={() => (mode = 'existing')}>Existing folder</button>
    </div>
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body">
    {#if mode === 'new'}
      <!-- svelte-ignore a11y_autofocus -->
      <input
        class="field"
        placeholder="Project name"
        bind:value={name}
        autofocus
        onkeydown={(e) => e.key === 'Enter' && name.trim() && create()}
      />
      <span class="label">Location</span>
    {:else}
      <span class="label">Folder on {dev.name}</span>
    {/if}

    {#if startRel !== null}
      <FolderBrowser api={dev.api} start={startRel} {known} bind:listing />
    {/if}

    {#if mode === 'new'}
      <label class="check">
        <input type="checkbox" bind:checked={git} />
        <span class="box"><Icon name="check" size={13} stroke={2.4} /></span>
        Start a git repository
      </label>
      <p class="path mono muted">{target || ' '}</p>
    {:else}
      <form class="paste" onsubmit={(e) => (e.preventDefault(), addPasted())}>
        <input class="field mono" placeholder="…or paste a full path" bind:value={pasted} />
        {#if pasted.trim()}<button class="btn outline">Add</button>{/if}
      </form>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    {#if mode === 'new'}
      <button class="btn primary" disabled={busy || !name.trim() || !listing} onclick={create}>
        {busy ? 'Creating…' : 'Create'}
      </button>
    {:else}
      <button class="btn primary" disabled={busy || !listing || listing.top} onclick={addCurrent}>
        {listing && !listing.top ? `Use “${listing.path.split('/').pop()}”` : 'Open a folder'}
      </button>
    {/if}
  </footer>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: 30;
  }
  .sheet {
    position: fixed;
    z-index: 31;
    top: 9vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(500px, calc(100vw - 24px));
    display: flex;
    flex-direction: column;
  }
  @media (max-width: 760px) {
    .sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 94dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 12px 6px 16px;
  }
  .tabs {
    display: inline-flex;
    gap: 2px;
    padding: 3px;
    border-radius: 999px;
    background: var(--bg-hover);
  }
  .tabs button {
    padding: 6px 14px;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
  }
  .tabs button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 var(--stroke) var(--ink);
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 8px 20px 4px;
  }
  .label {
    margin-top: 6px;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 4px;
    font-weight: 650;
    color: var(--fg-soft);
    cursor: pointer;
  }
  .check input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  .box {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    border: var(--stroke) solid var(--ink);
    border-radius: 7px;
    color: transparent;
  }
  .check input:checked + .box {
    background: var(--ink);
    color: var(--bg);
  }
  .check input:focus-visible + .box {
    outline: 2px solid var(--ink);
    outline-offset: 2px;
  }
  .path {
    margin: 0;
    min-height: 1.4em;
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .paste {
    display: flex;
    gap: 6px;
  }
  .paste .btn {
    height: 40px;
  }
  .error {
    margin: 0;
    color: var(--red);
    font-size: 13px;
  }
  footer {
    display: flex;
    justify-content: flex-end;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 38px;
  }
</style>
