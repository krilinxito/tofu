<script lang="ts">
  import type { Daemon } from '../api'
  import type { Entry } from '../types'
  import Icon from './Icon.svelte'
  import TreeNode from './TreeNode.svelte'

  let {
    api,
    project,
    entry,
    depth,
    all,
    selected,
    onopen,
  }: {
    api: Daemon
    project: string
    entry: Entry
    depth: number
    all: boolean
    selected: string
    onopen: (e: Entry) => void
  } = $props()

  let open = $state(false)
  let children = $state<Entry[] | null>(null)
  let error = $state('')

  async function toggle() {
    if (entry.type === 'file') return onopen(entry)
    open = !open
    if (open && !children) {
      try {
        children = await api.tree(project, entry.path, all)
      } catch (e) {
        error = e instanceof Error ? e.message : String(e)
      }
    }
  }
</script>

<button
  class="node"
  class:sel={selected === entry.path}
  class:secret={entry.secret}
  style:padding-left="{8 + depth * 14}px"
  onclick={toggle}
  title={entry.path}
>
  {#if entry.type === 'dir'}
    <span class="chev"><Icon name={open ? 'chevron-down' : 'chevron-right'} size={13} /></span>
    <Icon name={open ? 'folder-open' : 'folder'} size={15} />
  {:else}
    <span class="chev"></span>
    <Icon name={entry.secret ? 'lock' : 'file'} size={15} />
  {/if}
  <span class="nm">{entry.name}</span>
</button>

{#if open}
  {#if error}
    <p class="err" style:padding-left="{30 + depth * 14}px">{error}</p>
  {:else if children}
    {#each children as c (c.path)}
      <TreeNode {api} {project} entry={c} depth={depth + 1} {all} {selected} {onopen} />
    {:else}
      <p class="err muted" style:padding-left="{30 + depth * 14}px">Empty</p>
    {/each}
  {/if}
{/if}

<style>
  .node {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    height: 27px;
    padding-right: 8px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg-soft);
    font-size: 13px;
    text-align: left;
  }
  .node:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .node.sel {
    background: var(--bg-active);
    color: var(--fg);
  }
  .node.secret {
    color: var(--muted);
  }
  .chev {
    width: 13px;
    display: flex;
    color: var(--muted);
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .err {
    margin: 2px 0;
    font-size: 12px;
    color: var(--red);
  }
  .err.muted {
    color: var(--muted);
  }
</style>
