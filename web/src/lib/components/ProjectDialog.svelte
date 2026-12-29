<script lang="ts">
  import { untrack } from 'svelte'
  import { startFolder } from '../folders'
  import { inApp, native } from '../native'
  import { app, type Dev } from '../state.svelte'
  import type { DirListing, Project } from '../types'
  import FolderBrowser from './FolderBrowser.svelte'
  import Icon from './Icon.svelte'

  // New project (a fresh folder, optionally a git repo) or an existing folder
  // as a project, on one device. Folders are picked inside that device's
  // home folder (ADR 0006); any path can still be pasted. In the desktop app,
  // for this computer, the system's own folder picker works too (ADR 0026).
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
  // New project: a location chosen with the system's picker, instead of the list.
  let chosen = $state('')
  const picker = $derived(inApp && app.isLocal(dev.url))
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

  const parent = $derived(chosen || listing?.abs || '')
  const target = $derived(parent && name.trim() ? `${parent}${sep}${name.trim()}` : '')

  async function choose() {
    error = ''
    let p: string | null
    try {
      p = await native.pickFolder(chosen || listing?.abs)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
      return
    }
    if (!p) return
    if (mode === 'existing') run(() => dev.api.addProject(p))
    else chosen = p
  }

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
  const create = () => !busy && parent && name.trim() && run(() => dev.api.createProject(parent, name.trim(), git))
  const addCurrent = () => !busy && listing && !listing.top && run(() => dev.api.addProject(listing!.abs))
  const addPasted = () => !busy && pasted.trim() && run(() => dev.api.addProject(pasted.trim()))

  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      onclose()
    }
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet surface" role="dialog" aria-label="Project">
  <header>
    <div class="tabs">
      <button type="button" class:sel={mode === 'new'} onclick={() => (mode = 'new')}>New project</button>
      <button type="button" class:sel={mode === 'existing'} onclick={() => (mode = 'existing')}>Existing folder</button>
    </div>
    <button type="button" class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body scroll">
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

    {#if picker}
      <div class="pick">
        <button type="button" class="btn outline" disabled={busy} onclick={choose}>
          <Icon name="folder-open" size={15} />
          {mode === 'new' ? 'Choose where…' : 'Choose a folder…'}
        </button>
        {#if chosen && mode === 'new'}
          <span class="mono muted small chosen" title={chosen}>{chosen}</span>
          <button type="button" class="linkish small" onclick={() => (chosen = '')}>Use the list</button>
        {:else}
          <span class="muted small">{mode === 'new' ? 'or pick a place below' : 'with the system’s picker, or pick one below'}</span>
        {/if}
      </div>
    {/if}

    {#if startRel !== null && !(chosen && mode === 'new')}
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
      <button type="button" class="btn primary" disabled={busy || !name.trim() || !parent} onclick={create}>
        {busy ? 'Creating…' : 'Create'}
      </button>
    {:else}
      <button type="button" class="btn primary" disabled={busy || !listing || listing.top} onclick={addCurrent}>
        {listing && !listing.top ? `Use “${listing.path.split('/').pop()}”` : 'Open a folder'}
      </button>
    {/if}
  </footer>
</div>

<style>
  .pick {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    margin-bottom: 4px;
  }
  .pick .btn {
    flex: none;
    gap: 6px;
  }
  .small {
    font-size: 12px;
  }
  .chosen {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .linkish {
    flex: none;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    text-decoration: underline;
  }
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: var(--z-subsheet, 140);
  }
  .sheet {
    position: fixed;
    z-index: calc(var(--z-subsheet, 140) + 1);
    top: 7vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(500px, calc(100vw - 24px));
    max-height: 86vh;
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
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 12px 6px 16px;
  }
  .tabs {
    display: inline-flex;
    gap: 2px;
    padding: 3px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-side);
  }
  .tabs button {
    padding: 5px 12px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
  }
  .tabs button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 1px var(--ink);
  }
  .body {
    flex: 1;
    min-height: 0;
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
    flex: none;
    display: flex;
    justify-content: flex-end;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 38px;
  }
</style>
