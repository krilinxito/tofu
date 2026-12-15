<script lang="ts">
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import Loading from './Loading.svelte'
  import type { Daemon } from '../api'
  import { humanSize } from '../preview'
  import { app } from '../state.svelte'
  import type { Entry } from '../types'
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
    onclose,
  }: { api: Daemon; project: string; layout?: 'stack' | 'split'; onclose?: () => void } = $props()

  let dirs = $state<Record<string, Entry[]>>({}) // listings, by folder
  let errors = $state<Record<string, string>>({})
  let open = $state<Record<string, boolean>>({})
  let file = $state<Entry | null>(null)
  let rev = $state(0)
  let all = $state(false)
  let downloading = $state(false)

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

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
    else if (!open[path]) toggle(e)
  }

  /** Open folders whose parents are open too. */
  const shown = $derived(
    Object.keys(open).filter((p) => {
      const steps = p.split('/')
      return steps.every((_, i) => open[steps.slice(0, i + 1).join('/')])
    }),
  )
  const reload = () => ['', ...shown].forEach(load)

  $effect(() => {
    project
    file = null
    open = {}
  })
  $effect(() => {
    project
    all
    dirs = {}
    errors = {}
    queueMicrotask(reload) // later, so that opening a folder doesn't run this
  })

  $effect(() => {
    const paths = ['', ...shown, ...(file ? [file.path] : [])]
    app.watchFiles(api.dev.url, { project, paths }, (path) => {
      if (path === file?.path) rev++
      if (path === '' || open[path]) load(path)
    })
  })
  $effect(() => {
    const url = api.dev.url
    return () => app.watchFiles(url, null)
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
</script>

<div class="files {layout}" class:viewing={!!file}>
  <div class="tree-col" style:width={layout === 'split' && !app.narrow ? widths.css('tree') : undefined}>
    <div class="bar">
      <span class="label">{project}</span>
      <span class="grow"></span>
      <button class="btn icon sm" class:on={all} title={all ? 'Hide ignored folders' : 'Show ignored folders'} onclick={() => (all = !all)}>
        <Icon name="ellipsis" size={15} />
      </button>
      <button class="btn icon sm" title="Reload" onclick={reload}><Icon name="refresh-cw" size={14} /></button>
      {#if onclose}
        <button class="btn icon sm" title="Close" onclick={onclose}><Icon name="x" size={15} /></button>
      {/if}
    </div>
    <div class="tree scroll">
      {#if errors['']}
        <p class="note err">{errors['']}</p>
      {:else if !dirs['']}
        <Loading />
      {:else}
        {#each dirs[''] as e (e.path)}
          <TreeNode entry={e} depth={0} {dirs} {errors} {open} selected={file?.path ?? ''} ontoggle={toggle} />
        {:else}
          <p class="note muted">Empty folder</p>
        {/each}
      {/if}
    </div>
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
          <Cat mood="loaf" size={96} />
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
    padding: 0 6px 0 12px;
    border-bottom: 1px solid var(--line);
    flex: none;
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
