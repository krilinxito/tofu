<script lang="ts">
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import Loading from './Loading.svelte'
  import type { Daemon } from '../api'
  import { baseOf, indexChanges, parentOf, statusLabel, statusLetter } from '../files'
  import { humanSize } from '../preview'
  import { app } from '../state.svelte'
  import type { ChangesReport, Entry, FileChange } from '../types'
  import FilePreview from './FilePreview.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import TreeNode from './TreeNode.svelte'

  // File tree + viewer (DESIGN §16). "stack" shows the tree, then the file in
  // its place; "split" shows them side by side. Both follow what changes on
  // the device.
  let {
    api,
    project,
    layout = 'split',
    openTarget,
    onclose,
  }: { api: Daemon; project: string; layout?: 'stack' | 'split'; openTarget?: { path: string; nonce: number } | null; onclose?: () => void } = $props()

  let dirs = $state<Record<string, Entry[]>>({}) // listings, by folder
  let errors = $state<Record<string, string>>({})
  let open = $state<Record<string, boolean>>({})
  let file = $state<Entry | null>(null)
  let rev = $state(0)
  let all = $state(false)
  let downloading = $state(false)
  let mode = $state<'tree' | 'changes'>('tree')
  let report = $state.raw<ChangesReport | null>(null)
  let resetting = $state(false)

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
  const changeIdx = $derived(indexChanges(report?.changes ?? []))
  const changeCount = $derived(report?.changes.length ?? 0)
  const rootDeleted = $derived.by(() => {
    const xs = changeIdx.deletedByDir.get('')
    if (!xs?.length) return []
    const present = new Set((dirs[''] ?? []).map((x) => x.path))
    return xs.filter((x) => !present.has(x.path))
  })
  const filePath = $derived(file?.path ?? '')

  async function load(path: string) {
    const [p, a] = [project, all]
    try {
      const es = await api.tree(p, path, a)
      if (p !== project || a !== all) return
      dirs[path] = es
      delete errors[path]
      const now = file && es.find((e) => e.path === file!.path)
      if (now) file = now // its size and date
    } catch (e) {
      if (p === project && a === all) errors[path] = message(e)
    }
  }

  async function loadChanges() {
    const p = project
    try {
      const r = await api.changes(p)
      if (p === project) report = r
    } catch {
      /* keep last known changes if the device hiccups */
    }
  }

  async function resetBaseline() {
    if (resetting) return
    resetting = true
    const p = project
    try {
      const r = await api.resetChanges(p)
      if (p === project) report = r
    } catch (e) {
      app.notify(message(e), 'surprised')
    } finally {
      resetting = false
    }
  }

  function pick(e: Entry) {
    file = e
    rev = 0
  }
  function toggle(e: Entry) {
    if (e.type === 'file') return pick(e)
    open[e.path] = !open[e.path]
    if (open[e.path]) load(e.path)
  }

  /** Opens a path named in a file, and its folders in the tree. */
  async function openPath(path: string) {
    const steps = path.split('/')
    let dir = ''
    for (let i = 0; i < steps.length; i++) {
      dir = steps.slice(0, i).join('/')
      if (dir) open[dir] = true
      if (!dirs[dir]) await load(dir)
    }
    const e = dirs[dir]?.find((x) => x.path === path)
    if (!e) app.notify(`${path} isn’t in this project`, 'surprised')
    else if (e.type === 'file') pick(e)
    else {
      mode = 'tree'
      if (!open[path]) toggle(e)
    }
  }

  function openChange(c: FileChange) {
    if (c.status === 'deleted') return
    openPath(c.path)
  }

  /** Open folders whose parents are open too. */
  const shown = $derived(
    Object.keys(open).filter((p) => {
      const steps = p.split('/')
      return steps.every((_, i) => open[steps.slice(0, i + 1).join('/')])
    }),
  )
  const reload = () => {
    ;['', ...shown].forEach(load)
    loadChanges()
  }

  // Reset tree state when the device URL or project slug changes;
  // parent re-renders (e.g. session.updated) must not collapse open folders.
  let lastKey = ''
  let lastAll: boolean | null = null
  $effect(() => {
    const key = `${api.dev.url}\0${project}`
    const a = all
    if (key !== lastKey) {
      lastKey = key
      lastAll = a
      file = null
      open = {}
      dirs = {}
      errors = {}
      report = null
      queueMicrotask(reload)
    } else if (a !== lastAll) {
      lastAll = a
      queueMicrotask(reload)
    }
  })

  $effect(() => {
    const p = project
    const paths = ['', ...shown, ...(filePath ? [filePath] : [])]
    app.watchFiles(api.dev.url, { project: p, paths }, (path) => {
      if (path === filePath) rev++
      if (path === '' || open[path]) load(path)
      loadChanges()
    })
  })
  $effect(() => {
    const url = api.dev.url
    return () => app.watchFiles(url, null)
  })
  // Refresh project-wide changes (including inside closed folders) lightly.
  $effect(() => {
    const p = project
    if (app.hidden) return
    const t = window.setInterval(() => {
      if (p === project && !app.hidden) loadChanges()
    }, 3000)
    return () => clearInterval(t)
  })
  // Nobody was watching while the phone slept.
  let woke = app.wake
  $effect(() => {
    if (app.wake === woke) return
    woke = app.wake
    queueMicrotask(() => {
      rev++
      reload()
    })
  })

  let lastTargetNonce = 0
  $effect(() => {
    const t = openTarget
    if (!t || !t.path || t.nonce === lastTargetNonce) return
    lastTargetNonce = t.nonce
    const rel = t.path.replace(/\\/g, '/').replace(/^\/+/, '')
    const parts = rel.split('/')
    let cur = ''
    const folders: string[] = ['']
    for (let i = 0; i < parts.length - 1; i++) {
      cur = cur ? `${cur}/${parts[i]}` : parts[i]
      open[cur] = true
      folders.push(cur)
    }
    mode = 'tree'
    file = { name: baseOf(rel), path: rel, type: 'file', size: 0, mtime: 0 }
    rev++
    Promise.all(folders.map((f) => load(f))).then(() => {
      const parent = parentOf(rel)
      const found = (dirs[parent] ?? []).find((e) => e.path === rel)
      if (found) file = found
    })
  })

  async function download() {
    if (!file) return
    downloading = true
    try {
      const a = document.createElement('a')
      a.href = (await api.fileLink(project, file.path)) + '?download=1'
      a.download = file.name
      a.click()
    } catch (e) {
      app.notify(message(e), 'surprised')
    } finally {
      downloading = false
    }
  }

  function clock(unix?: number) {
    if (!unix) return ''
    return new Date(unix * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  }
</script>

<div class="files {layout}" class:viewing={!!file}>
  <div class="tree-col" style:width={layout === 'split' && !app.narrow ? widths.css('tree') : undefined}>
    <div class="bar">
      <div class="tabs" role="tablist" aria-label="Files view">
        <button role="tab" aria-selected={mode === 'tree'} class:sel={mode === 'tree'} onclick={() => (mode = 'tree')}>Files</button>
        <button role="tab" aria-selected={mode === 'changes'} class:sel={mode === 'changes'} onclick={() => (mode = 'changes')}>
          Changes{#if changeCount}<span class="cnt">{changeCount}</span>{/if}
        </button>
      </div>
      <span class="grow"></span>
      {#if mode === 'tree'}
        <button class="btn icon sm" class:on={all} title={all ? 'Hide ignored folders' : 'Show ignored folders'} onclick={() => (all = !all)}>
          <Icon name="ellipsis" size={15} />
        </button>
      {/if}
      <button class="btn icon sm" title="Reload" onclick={reload}><Icon name="refresh-cw" size={14} /></button>
      {#if onclose}
        <button class="btn icon sm" title="Close" onclick={onclose}><Icon name="x" size={15} /></button>
      {/if}
    </div>

    {#if mode === 'tree'}
      <div class="tree scroll">
        {#if errors['']}
          <p class="note err">{errors['']}</p>
        {:else if !dirs['']}
          <Loading />
        {:else}
          {#each dirs[''] as e (e.path)}
            <TreeNode entry={e} depth={0} {dirs} {errors} {open} selected={filePath} changes={changeIdx} ontoggle={toggle} />
          {/each}
          {#each rootDeleted as d (d.path)}
            <div class="deleted-root" title="{d.path} · Deleted">
              <span class="chev"></span>
              <Icon name={d.kind === 'dir' ? 'folder' : 'file'} size={15} />
              <span class="nm">{baseOf(d.path)}</span>
              <span class="badge mono st-deleted">D</span>
            </div>
          {/each}
          {#if dirs[''].length === 0 && rootDeleted.length === 0}
            <p class="note muted">Empty folder</p>
          {/if}
        {/if}
      </div>
    {:else}
      <div class="subbar">
        <span class="muted small">
          {#if report?.source === 'git'}
            Git changes
          {:else if report?.since}
            Since {clock(report.since)} (no git)
          {:else}
            Tracking changes
          {/if}
        </span>
        {#if report?.source === 'snapshot'}
          <button class="link small" disabled={resetting} onclick={resetBaseline} title="Mark current files as the new baseline">
            Reset base
          </button>
        {/if}
      </div>
      <div class="tree scroll">
        {#if !report}
          <Loading />
        {:else if report.changes.length === 0}
          <p class="note muted">No changes yet</p>
        {:else}
          {#each report.changes as c (c.path + ':' + c.status)}
            {@const dir = parentOf(c.path)}
            <button
              class="ch-row"
              class:sel={filePath === c.path}
              class:deleted={c.status === 'deleted'}
              disabled={c.status === 'deleted'}
              onclick={() => openChange(c)}
              title={c.from ? `${c.from} → ${c.path}` : `${c.path} · ${statusLabel[c.status]}`}
            >
              <Icon name={c.kind === 'dir' ? 'folder' : 'file'} size={14} />
              <span class="ch-main">
                <span class="ch-name">{baseOf(c.path)}</span>
                {#if dir}<span class="ch-dir muted mono">{dir}</span>{/if}
              </span>
              <span class="badge mono st-{c.status}">{statusLetter[c.status]}</span>
            </button>
          {/each}
          {#if report.capped}
            <p class="note muted small">Large folder: showing changes within the first 20,000 entries.</p>
          {/if}
        {/if}
      </div>
    {/if}
  </div>

  {#if layout === 'split' && !app.narrow}<Resizer name="tree" panel="before" min={200} max={600} />{/if}
  {#if file || layout === 'split'}
    <div class="view-col">
      {#if file}
        <div class="bar">
          {#if layout === 'stack'}
            <button class="btn icon sm" title="Back to files" onclick={() => (file = null)}>
              <Icon name="arrow-left" size={15} />
            </button>
          {/if}
          <span class="path mono" title={file.path}>&lrm;{file.path}</span>
          <span class="grow"></span>
          <span class="label">{humanSize(file.size)}</span>
          {#if !file.secret}
            <button class="btn icon sm" title="Download" disabled={downloading} onclick={download}><Icon name="download" size={14} /></button>
          {/if}
        </div>
        <div class="viewer">
          {#key file.path}<FilePreview {api} {project} entry={file} {rev} onopen={openPath} />{/key}
        </div>
      {:else}
        <div class="pick muted">
          <Cat mood="reading" size={96} />
          <span>Pick a file</span>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .files {
    display: flex;
    height: 100%;
    min-height: 0;
  }
  .tree-col,
  .view-col {
    display: flex;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
  }
  .split .tree-col {
    width: 300px;
    flex: none;
    border-right: 1px solid var(--line);
  }
  .split .view-col {
    flex: 1;
  }
  .stack .tree-col,
  .stack .view-col {
    flex: 1;
  }
  .stack.viewing .tree-col {
    display: none;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 40px;
    padding: 0 6px 0 8px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .tabs {
    display: inline-flex;
    gap: 2px;
    padding: 2px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-side);
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 24px;
    padding: 0 9px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
  }
  .tabs button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 1px var(--ink);
  }
  .cnt {
    min-width: 16px;
    padding: 0 4px;
    border-radius: 3px;
    background: var(--bg-active);
    color: var(--fg);
    font-size: 10.5px;
    font-variant-numeric: tabular-nums;
  }
  .subbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .small {
    font-size: 11.5px;
  }
  .link {
    border: 0;
    padding: 0;
    background: none;
    color: var(--fg);
    font-weight: 700;
    text-decoration: underline;
    cursor: pointer;
  }
  .link:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .grow {
    flex: 1;
  }
  .sm {
    width: 26px;
    height: 26px;
  }
  .on {
    color: var(--accent);
  }
  .path {
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }
  .tree {
    flex: 1;
    padding: 6px;
  }
  .deleted-root {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 27px;
    padding: 0 8px;
    color: var(--muted);
    font-size: 13px;
    opacity: 0.72;
  }
  .deleted-root .chev {
    width: 13px;
    flex: none;
  }
  .deleted-root .nm {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-decoration: line-through;
  }
  .ch-row {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    padding: 5px 8px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--fg-soft);
    font-size: 13px;
    text-align: left;
  }
  .ch-row:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .ch-row.sel {
    background: var(--bg-active);
    color: var(--fg);
  }
  .ch-row.deleted {
    opacity: 0.7;
    cursor: default;
  }
  .ch-row.deleted .ch-name {
    text-decoration: line-through;
  }
  .ch-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    line-height: 1.25;
  }
  .ch-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .ch-dir {
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .badge {
    flex: none;
    font-size: 10.5px;
    font-weight: 800;
  }
  .st-added {
    color: var(--green);
  }
  .st-modified {
    color: var(--amber);
  }
  .st-deleted {
    color: var(--red);
  }
  .st-renamed {
    color: var(--blue);
  }
  .viewer {
    flex: 1;
    min-height: 0;
  }
  .note {
    margin: 8px;
    font-size: 13px;
  }
  .err {
    color: var(--red);
  }
  .pick {
    margin: auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    font-size: 13px;
  }
</style>
