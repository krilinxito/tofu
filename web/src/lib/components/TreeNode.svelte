<script lang="ts">
  import type { Entry } from '../types'
  import Icon from './Icon.svelte'
  import TreeNode from './TreeNode.svelte'

  // One row of the tree; what's open and loaded belongs to Files.svelte.
  let {
    entry,
    depth,
    dirs,
    errors,
    open,
    selected,
    ontoggle,
  }: {
    entry: Entry
    depth: number
    dirs: Record<string, Entry[]>
    errors: Record<string, string>
    open: Record<string, boolean>
    selected: string
    ontoggle: (e: Entry) => void
  } = $props()

  const isOpen = $derived(entry.type === 'dir' && !!open[entry.path])
</script>

<button
  class="node"
  class:sel={selected === entry.path}
  class:secret={entry.secret}
  style:padding-left="{8 + depth * 14}px"
  onclick={() => ontoggle(entry)}
  title={entry.path}
>
  {#if entry.type === 'dir'}
    <span class="chev"><Icon name={isOpen ? 'chevron-down' : 'chevron-right'} size={13} /></span>
    <Icon name={isOpen ? 'folder-open' : 'folder'} size={15} />
  {:else}
    <span class="chev"></span>
    <Icon name={entry.secret ? 'lock' : 'file'} size={15} />
  {/if}
  <span class="nm">{entry.name}</span>
</button>

{#if isOpen}
  {#if errors[entry.path]}
    <p class="err" style:padding-left="{30 + depth * 14}px">{errors[entry.path]}</p>
  {:else if dirs[entry.path]}
    {#each dirs[entry.path] as c (c.path)}
      <TreeNode entry={c} depth={depth + 1} {dirs} {errors} {open} {selected} {ontoggle} />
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
