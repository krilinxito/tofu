<script lang="ts">
  import type { Daemon } from '../api'
  import { humanSize } from '../preview'
  import type { Entry } from '../types'
  import FilePreview from './FilePreview.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import TreeNode from './TreeNode.svelte'

  // Read-only file tree + preview (DESIGN §16). "stack" shows the tree, then the
  // file in its place; "split" shows them side by side.
  let {
    api,
    project,
    layout = 'split',
    onclose,
  }: { api: Daemon; project: string; layout?: 'stack' | 'split'; onclose?: () => void } = $props()

  let roots = $state<Entry[] | null>(null)
  let error = $state('')
  let file = $state<Entry | null>(null)
  let all = $state(false)
  let gen = $state(0) // remounts the tree on reload

  $effect(() => {
    const p = project
    const a = all
    gen
    roots = null
    error = ''
    api
      .tree(p, '', a)
      .then((es) => (roots = es))
      .catch((e) => (error = e instanceof Error ? e.message : String(e)))
  })
  $effect(() => {
    project
    file = null
  })
</script>

<div class="files {layout}" class:viewing={!!file}>
  <div class="tree-col">
    <div class="bar">
      <span class="label">{project}</span>
      <span class="grow"></span>
      <button class="btn icon sm" class:on={all} title={all ? 'Hide ignored folders' : 'Show ignored folders'} onclick={() => (all = !all)}>
        <Icon name="ellipsis" size={15} />
      </button>
      <button class="btn icon sm" title="Reload" onclick={() => gen++}><Icon name="refresh-cw" size={14} /></button>
      {#if onclose}
        <button class="btn icon sm" title="Close" onclick={onclose}><Icon name="x" size={15} /></button>
      {/if}
    </div>
    <div class="tree scroll">
      {#if error}
        <p class="note err">{error}</p>
      {:else if !roots}
        <p class="note muted">Loading…</p>
      {:else}
        {#key gen + String(all)}
          {#each roots as e (e.path)}
            <TreeNode {api} {project} entry={e} depth={0} {all} selected={file?.path ?? ''} onopen={(f) => (file = f)} />
          {:else}
            <p class="note muted">Empty folder</p>
          {/each}
        {/key}
      {/if}
    </div>
  </div>

  {#if file || layout === 'split'}
    <div class="view-col">
      {#if file}
        <div class="bar">
          {#if layout === 'stack'}
            <button class="btn icon sm" title="Back to files" onclick={() => (file = null)}>
              <Icon name="arrow-left" size={15} />
            </button>
          {/if}
          <span class="path mono" title={file.path}>{file.path}</span>
          <span class="grow"></span>
          <span class="label">{humanSize(file.size)}</span>
        </div>
        <div class="viewer">
          <FilePreview {api} {project} entry={file} />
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
