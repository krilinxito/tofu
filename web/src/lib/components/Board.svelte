<script lang="ts">
  import Loading from './Loading.svelte'
  import { app, type Dev } from '../state.svelte'
  import { columns, inColumn, milestones, progress } from '../board'
  import type { Card, CardStatus, Project, Roadmap } from '../types'
  import CardDialog from './CardDialog.svelte'
  import Icon from './Icon.svelte'

  // A project's board (DESIGN §17): its cards are files in .tofu/cards, so
  // they travel with git; a card changed on another device shows up here
  // after a pull. Read again every few seconds while open.
  let { dev, project, onclose }: { dev: Dev; project: Project; onclose?: () => void } = $props()

  let cards = $state<Card[] | null>(null)
  let roadmap = $state<Roadmap | null>(null)
  let error = $state('')
  let filter = $state('')
  let open = $state<Card | 'new' | null>(null)
  let showMap = $state(false)
  let editing = $state<string | null>(null) // the roadmap's text while edited
  let dragged = $state<string | null>(null)
  let over = $state<CardStatus | null>(null)

  const names = $derived(milestones(cards ?? [], roadmap))
  const here = (c: Card) => (c.session ? dev.sessions.find((s) => s.id === c.session) : undefined)

  async function load(signal?: AbortSignal) {
    try {
      const [cs, rm] = await Promise.all([dev.api.cards(project.id, signal), dev.api.roadmap(project.id, signal)])
      cards = cs
      if (editing === null) roadmap = rm
      error = ''
    } catch (e) {
      if (!signal?.aborted) error = e instanceof Error ? e.message : String(e)
    }
  }

  $effect(() => {
    const ac = new AbortController()
    load(ac.signal)
    const t = setInterval(() => document.visibilityState === 'visible' && !open && load(ac.signal), 4000)
    return () => {
      clearInterval(t)
      ac.abort()
    }
  })

  async function move(id: string, status: CardStatus) {
    const c = cards?.find((x) => x.id === id)
    if (!c || c.status === status) return
    const before = c.status
    c.status = status // at once; undone if the device says no
    try {
      Object.assign(c, await dev.api.changeCard(project.id, c.id, c.etag, { status }))
    } catch (e) {
      c.status = before
      error = e instanceof Error ? e.message : String(e)
      load()
    }
  }

  function saved(c: Card | null) {
    open = null
    load()
    void c
  }

  async function saveMap() {
    if (editing === null) return
    try {
      roadmap = await dev.api.saveRoadmap(project.id, roadmap?.etag ?? '', editing)
      editing = null
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
</script>

<div class="board">
  <div class="bar">
    {#if onclose}
      <button class="btn icon sm" title="Back" onclick={onclose}><Icon name="arrow-left" size={16} /></button>
    {/if}
    <div class="chips scroll-x">
      <button class:sel={!filter} onclick={() => (filter = '')}>All</button>
      {#each names as m (m)}
        <button class:sel={filter === m} onclick={() => (filter = filter === m ? '' : m)}>{m}</button>
      {/each}
    </div>
    <span class="grow"></span>
    <button class="btn icon sm" class:on={showMap} title="Roadmap" onclick={() => (showMap = !showMap)}><Icon name="map" size={16} /></button>
    <button class="btn icon sm" title="New card" onclick={() => (open = 'new')}><Icon name="plus" size={17} /></button>
  </div>

  {#if error}<p class="error">{error}</p>{/if}

  {#if showMap}
    <section class="map">
      {#if editing !== null}
        <textarea class="field mono" rows="10" bind:value={editing} placeholder={'## v0.2\n- [ ] something to do\n- [x] something done'}></textarea>
        <div class="map-actions">
          <span class="muted small">Milestones are <span class="mono">##</span> headings with a checklist, in .tofu/roadmap.md.</span>
          <span class="grow"></span>
          <button class="btn" onclick={() => (editing = null)}>Cancel</button>
          <button class="btn primary" onclick={saveMap}>Save</button>
        </div>
      {:else}
        {#each roadmap?.milestones ?? [] as m (m.title)}
          {@const [done, all] = progress(roadmap, m.title)}
          <button class="ms" class:sel={filter === m.title} onclick={() => (filter = filter === m.title ? '' : m.title)}>
            <span class="ms-title">{m.title}</span>
            <span class="track"><span class="fill" style:width="{all ? (done / all) * 100 : 0}%"></span></span>
            <span class="muted small num">{done}/{all}</span>
          </button>
        {:else}
          <p class="muted small">No roadmap yet.</p>
        {/each}
        <button class="btn sm-btn" onclick={() => (editing = roadmap?.text ?? '')}><Icon name="pencil" size={14} /> Edit roadmap</button>
      {/if}
    </section>
  {/if}

  {#if !cards}
    <div class="note"><Loading /></div>
  {:else}
    <div class="cols" class:narrow={app.narrow}>
      {#each columns as col (col.status)}
        {@const list = inColumn(cards, col.status, filter)}
        <section
          class="col"
          class:over={over === col.status}
          role="list"
          aria-label={col.label}
          ondragover={(e) => {
            if (!dragged) return
            e.preventDefault()
            over = col.status
          }}
          ondragleave={() => over === col.status && (over = null)}
          ondrop={(e) => {
            e.preventDefault()
            if (dragged) move(dragged, col.status)
            dragged = over = null
          }}
        >
          <h3><span>{col.label}</span> <span class="muted num">{list.length}</span></h3>
          <div class="cards">
            {#each list as c (c.id)}
              {@const s = here(c)}
              <button
                class="card surface"
                class:dragging={dragged === c.id}
                draggable={!app.narrow}
                ondragstart={(e) => {
                  dragged = c.id
                  e.dataTransfer?.setData('text/plain', c.id)
                }}
                ondragend={() => (dragged = over = null)}
                onclick={() => (open = c)}
              >
                <span class="t">{c.title}</span>
                {#if c.body}<span class="b muted">{c.body}</span>{/if}
                <span class="tags">
                  {#if c.role}<span class="tag">{c.role}</span>{/if}
                  {#if c.depends_on?.length}<span class="tag mono" title="Depends on: {c.depends_on.join(', ')}">← {c.depends_on.join(', ')}</span>{/if}
                  {#if c.verify_cmd}<span class="tag mono" title="Verification gate: {c.verify_cmd}">✓ {c.verify_cmd}</span>{/if}
                  {#if c.milestone}<span class="tag">{c.milestone}</span>{/if}
                  {#if c.branch}<span class="tag mono"><Icon name="git-branch" size={11} /> {c.branch.replace(/^tofu\//, '')}</span>{/if}
                  {#if c.blocked_reason}<span class="tag blocked" title={c.blocked_reason}>blocked</span>{/if}
                  {#if s}<span class="tag live">session</span>
                  {:else if c.device && c.device !== dev.name}<span class="tag muted">on {c.device}</span>{/if}
                </span>
              </button>
            {:else}
              {#if col.status === 'todo'}
                <button class="empty muted" onclick={() => (open = 'new')}><Icon name="plus" size={14} /> Add a card</button>
              {/if}
            {/each}
          </div>
        </section>
      {/each}
    </div>
  {/if}
</div>

{#if open}
  <CardDialog
    {dev}
    {project}
    card={open === 'new' ? null : open}
    milestones={names}
    onclose={() => (open = null)}
    onsaved={saved}
  />
{/if}

<style>
  .board {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 44px;
    padding: 0 8px 0 10px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .chips {
    display: flex;
    gap: 4px;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .chips button {
    padding: 4px 10px;
    border: 1px solid transparent;
    border-radius: 5px;
    background: none;
    color: var(--fg-soft);
    white-space: nowrap;
    font-weight: 650;
  }
  .chips button.sel {
    border-color: var(--line-strong, var(--line));
    border-bottom: 2px solid var(--ink);
    background: var(--bg-raise);
    color: var(--fg);
  }
  .grow {
    flex: 1;
  }
  .sm {
    width: 32px;
    height: 32px;
  }
  .on {
    background: var(--bg-active);
  }
  .error {
    margin: 8px 14px 0;
    color: var(--red);
    font-size: 13px;
  }
  .note {
    margin: 14px;
    font-size: 13px;
  }
  .map {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 14px 12px;
    border-bottom: 1px solid var(--line);
    flex: none;
    max-height: 45%;
    overflow-y: auto;
  }
  .map textarea {
    height: auto;
    padding: 10px 12px;
    resize: vertical;
    font-size: 13px;
  }
  .map-actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .ms {
    display: grid;
    grid-template-columns: minmax(80px, 200px) 1fr auto;
    align-items: center;
    gap: 12px;
    padding: 4px 8px;
    border: 0;
    border-radius: 10px;
    background: none;
    text-align: left;
  }
  .ms:hover,
  .ms.sel {
    background: var(--bg-hover);
  }
  .ms-title {
    font-weight: 700;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-active);
    overflow: hidden;
  }
  .fill {
    display: block;
    height: 100%;
    border-radius: 999px;
    background: var(--ink);
  }
  .sm-btn {
    align-self: flex-start;
    height: 30px;
    margin-top: 4px;
    font-size: 13px;
  }
  .small {
    font-size: 12.5px;
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
  .cols {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: repeat(5, minmax(195px, 1fr));
    gap: 10px;
    padding: 12px;
    overflow-x: auto;
  }
  .cols.narrow {
    grid-template-columns: repeat(5, 84vw);
    scroll-snap-type: x mandatory;
  }
  .narrow .col {
    scroll-snap-align: start;
  }
  .col {
    display: flex;
    flex-direction: column;
    min-height: 0;
    border-radius: 14px;
    background: var(--bg-side);
    transition: box-shadow 0.12s;
  }
  .col.over {
    box-shadow: inset 0 0 0 var(--stroke) var(--ink);
  }
  h3 {
    display: flex;
    gap: 6px;
    margin: 0;
    padding: 10px 12px 6px;
    font-size: 13.5px;
  }
  .cards {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 4px 8px 10px;
    overflow-y: auto;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 10px 12px;
    text-align: left;
    cursor: pointer;
  }
  .card:hover {
    border-color: var(--ink);
  }
  .card.dragging {
    opacity: 0.4;
  }
  .t {
    font-weight: 700;
    line-height: 1.3;
  }
  .b {
    font-size: 12.5px;
    line-height: 1.4;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    white-space: pre-line;
  }
  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .tags:empty {
    display: none;
  }
  .tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 7px;
    border-radius: 3px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--muted);
    background: var(--bg-raise);
    font-size: 11.5px;
    font-weight: 650;
  }
  .tag.live {
    border-color: color-mix(in srgb, var(--blue) 45%, var(--line));
    border-bottom-color: var(--blue);
    background: color-mix(in srgb, var(--blue) 9%, var(--bg-raise));
    color: var(--blue);
  }
  .tag.blocked {
    border-color: color-mix(in srgb, var(--red) 45%, var(--line));
    border-bottom-color: var(--red);
    background: color-mix(in srgb, var(--red) 9%, var(--bg-raise));
    color: var(--red);
  }
  .empty {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 10px 12px;
    border: var(--stroke) dashed var(--line);
    border-radius: 12px;
    background: none;
    font-size: 13px;
  }
</style>
