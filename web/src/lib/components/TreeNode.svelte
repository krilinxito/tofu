<script lang="ts">
  import { baseOf, statusLabel, statusLetter, type ChangeIndex } from '../files'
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
    changes,
    ontoggle,
  }: {
    entry: Entry
    depth: number
    dirs: Record<string, Entry[]>
    errors: Record<string, string>
    open: Record<string, boolean>
    selected: string
    changes?: ChangeIndex
    ontoggle: (e: Entry) => void
  } = $props()

  const isOpen = $derived(entry.type === 'dir' && !!open[entry.path])
  const direct = $derived(changes?.byPath.get(entry.path))
  const mark = $derived(entry.type === 'dir' && !direct ? changes?.dirMarks.get(entry.path) : undefined)
  const deleted = $derived.by(() => {
    if (!isOpen || !changes) return []
    const xs = changes.deletedByDir.get(entry.path)
    if (!xs?.length) return []
    const present = new Set((dirs[entry.path] ?? []).map((x) => x.path))
    return xs.filter((x) => !present.has(x.path))
  })
</script>

<button
  class="node"
  class:sel={selected === entry.path}
  class:secret={entry.secret}
  class:ch-added={direct?.status === 'added'}
  class:ch-modified={direct?.status === 'modified'}
  class:ch-renamed={direct?.status === 'renamed'}
  style:padding-left="{8 + depth * 14}px"
  onclick={() => ontoggle(entry)}
  title={direct ? `${entry.path} · ${statusLabel[direct.status]}` : entry.path}
>
  {#if entry.type === 'dir'}
    <span class="chev"><Icon name={isOpen ? 'chevron-down' : 'chevron-right'} size={13} /></span>
    <Icon name={isOpen ? 'folder-open' : 'folder'} size={15} />
  {:else}
    <span class="chev"></span>
    <Icon name={entry.secret ? 'lock' : 'file'} size={15} />
  {/if}
  <span class="nm">{entry.name}</span>
  {#if direct}
    <span class="badge mono st-{direct.status}" title={statusLabel[direct.status]}>{statusLetter[direct.status]}</span>
  {:else if mark}
    <span class="cdot st-{mark}" title="Contains changes"></span>
  {/if}
</button>

{#if isOpen}
  {#if errors[entry.path]}
    <p class="err" style:padding-left="{30 + depth * 14}px">{errors[entry.path]}</p>
  {:else if dirs[entry.path]}
    {#each dirs[entry.path] as c (c.path)}
      <TreeNode entry={c} depth={depth + 1} {dirs} {errors} {open} {selected} {changes} {ontoggle} />
    {/each}
    {#each deleted as d (d.path)}
      <div class="node deleted" style:padding-left="{8 + (depth + 1) * 14}px" title="{d.path} · Deleted">
        <span class="chev"></span>
        <Icon name={d.kind === 'dir' ? 'folder' : 'file'} size={15} />
        <span class="nm">{baseOf(d.path)}</span>
        <span class="badge mono st-deleted" title="Deleted">D</span>
      </div>
    {/each}
    {#if dirs[entry.path].length === 0 && deleted.length === 0}
      <p class="err muted" style:padding-left="{30 + depth * 14}px">Empty</p>
    {/if}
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
  button.node:hover {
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
  .node.deleted {
    color: var(--muted);
    opacity: 0.72;
  }
  .node.deleted .nm {
    text-decoration: line-through;
  }
  .node.ch-added .nm {
    color: var(--green);
  }
  .node.ch-modified .nm {
    color: var(--amber);
  }
  .node.ch-renamed .nm {
    color: var(--blue);
  }
  .chev {
    width: 13px;
    flex: none;
    display: flex;
    color: var(--muted);
  }
  .nm {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .badge {
    flex: none;
    font-size: 10.5px;
    font-weight: 800;
    line-height: 1;
  }
  .cdot {
    flex: none;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    margin-right: 2px;
  }
  .st-added {
    color: var(--green);
  }
  .cdot.st-added {
    background: var(--green);
  }
  .st-modified {
    color: var(--amber);
  }
  .cdot.st-modified {
    background: var(--amber);
  }
  .st-deleted {
    color: var(--red);
  }
  .cdot.st-deleted {
    background: var(--red);
  }
  .st-renamed {
    color: var(--blue);
  }
  .cdot.st-renamed {
    background: var(--blue);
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
