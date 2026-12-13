<script lang="ts">
  import type { Daemon } from '../api'
  import type { DirListing } from '../types'
  import Icon from './Icon.svelte'

  // Walks folders inside the device's home (ADR 0006). `listing` is the
  // folder currently open; the parent dialog uses listing.abs.
  let {
    api,
    start = '',
    known = [],
    listing = $bindable(null),
  }: { api: Daemon; start?: string; known?: string[]; listing?: DirListing | null } = $props()

  let error = $state('')
  let loading = $state(false)

  async function open(path: string) {
    loading = true
    error = ''
    try {
      listing = await api.dirs(path)
    } catch (e) {
      // A remembered start folder may be gone: fall back to home.
      if (path) return open('')
      error = e instanceof Error ? e.message : String(e)
    } finally {
      loading = false
    }
  }

  $effect(() => {
    open(start)
  })

  const crumbs = $derived.by(() => {
    if (!listing) return []
    const home = listing.home.split(/[\\/]/).pop() || listing.home
    const out = [{ name: home, path: '' }]
    let acc = ''
    for (const seg of listing.path.split('/').filter(Boolean)) {
      acc = acc ? `${acc}/${seg}` : seg
      out.push({ name: seg, path: acc })
    }
    return out
  })
  const isKnown = (abs: string) => known.includes(abs.toLowerCase())
</script>

<div class="browser">
  <div class="crumbs">
    {#if listing && !listing.top}
      <button class="btn icon sm" title="Up" onclick={() => open(listing!.parent)}><Icon name="arrow-left" size={15} /></button>
    {/if}
    {#each crumbs as c, i (c.path)}
      {#if i > 0}<span class="sep">/</span>{/if}
      <button class="crumb" class:last={i === crumbs.length - 1} onclick={() => open(c.path)}>{c.name}</button>
    {/each}
  </div>
  <div class="list scroll" class:loading>
    {#if error}
      <p class="note err">{error}</p>
    {:else if listing}
      {#each listing.dirs as d (d.path)}
        <button class="dir" onclick={() => open(d.path)}>
          <Icon name={d.git ? 'git-branch' : 'folder'} size={16} />
          <span class="nm">{d.name}</span>
          {#if isKnown(d.abs)}<span class="tag">added</span>{/if}
          <Icon name="chevron-right" size={14} />
        </button>
      {:else}
        <p class="note muted">No folders here</p>
      {/each}
    {/if}
  </div>
</div>

<style>
  .browser {
    border: var(--stroke) solid var(--line);
    border-radius: 14px;
    background: var(--bg);
    overflow: hidden;
  }
  .crumbs {
    display: flex;
    align-items: center;
    gap: 2px;
    min-height: 40px;
    padding: 4px 8px;
    border-bottom: var(--stroke) solid var(--line);
    overflow-x: auto;
    white-space: nowrap;
    scrollbar-width: none;
  }
  .sm {
    width: 28px;
    height: 28px;
  }
  .crumb {
    border: 0;
    background: none;
    padding: 3px 6px;
    border-radius: 8px;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .crumb:hover {
    background: var(--bg-hover);
  }
  .crumb.last {
    color: var(--fg);
  }
  .sep {
    color: var(--muted);
  }
  .list {
    height: 230px;
    padding: 4px;
  }
  .list.loading {
    opacity: 0.6;
  }
  .dir {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    height: 34px;
    padding: 0 10px;
    border: 0;
    border-radius: 10px;
    background: none;
    color: var(--fg-soft);
    text-align: left;
    font-weight: 600;
  }
  .dir:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .nm {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tag {
    font-size: 11.5px;
    color: var(--muted);
  }
  .dir :global(svg:last-child) {
    color: var(--muted);
  }
  .note {
    margin: 10px;
    font-size: 13px;
  }
  .err {
    color: var(--red);
  }
</style>
