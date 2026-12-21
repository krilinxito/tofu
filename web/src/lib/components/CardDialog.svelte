<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import { app, type Dev } from '../state.svelte'
  import { columns } from '../board'
  import { kindLabel } from '../sessions'
  import type { Card, CardStatus, Project } from '../types'
  import { parsePct } from '../usage'
  import AgentIcon from './AgentIcon.svelte'
  import Icon from './Icon.svelte'

  // A card: its title, column, milestone and notes, and the button that
  // starts a session to work on it (DESIGN §17).
  let {
    dev,
    project,
    card,
    milestones,
    onclose,
    onsaved,
  }: {
    dev: Dev
    project: Project
    card: Card | null // null = a new one
    milestones: string[]
    onclose: () => void
    onsaved: (c: Card | null) => void // null = deleted
  } = $props()

  // svelte-ignore state_referenced_locally
  const start = card
  let title = $state(start?.title ?? '')
  let status = $state<CardStatus>(start?.status ?? 'todo')
  let milestone = $state(start?.milestone ?? '')
  let body = $state(start?.body ?? '')
  let etag = start?.etag ?? ''
  let busy = $state(false)
  let error = $state('')

  // Starting a session from it.
  const kinds = $derived((dev.info?.agents ?? []).filter((k) => k !== 'shell'))
  let kind = $state('')
  let ownTree = $state(false)
  let warn = $state('')
  let stop = $state('')
  let defaults = { warn: 0, stop: 0 }
  const git = $derived(project.vcs === 'git')
  const linked = $derived(card?.session ? dev.sessions.find((s) => s.id === card.session) : undefined)

  $effect(() => {
    if (!kind && kinds.length) kind = kinds.includes('claude') ? 'claude' : kinds[0]
  })
  $effect(() => {
    if (!card) return
    dev.api
      .settings()
      .then((s) => {
        defaults = { warn: s.budget.warn_pct, stop: s.budget.stop_pct }
        warn = String(s.budget.warn_pct)
        stop = String(s.budget.stop_pct)
      })
      .catch(() => {})
  })

  const changed = $derived(
    !card || title !== card.title || status !== card.status || milestone !== (card.milestone ?? '') || body !== card.body,
  )

  async function run(f: () => Promise<void>) {
    busy = true
    error = ''
    try {
      await f()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  const save = () =>
    run(async () => {
      const c = { title: title.trim(), status, milestone: milestone.trim(), body }
      onsaved(card ? await dev.api.changeCard(project.id, card.id, etag, c) : await dev.api.addCard(project.id, c))
    })

  const remove = () =>
    run(async () => {
      if (!card || !(await dialog.confirm({ title: `Delete “${card.title}”?`, body: 'Its file in .tofu/cards goes too.', ok: 'Delete', danger: true })))
        return
      await dev.api.removeCard(project.id, card.id, etag)
      onsaved(null)
    })

  const begin = () =>
    run(async () => {
      if (!card) return
      if (changed) {
        // Start from what is on screen.
        etag = (await dev.api.changeCard(project.id, card.id, etag, { title: title.trim(), milestone: milestone.trim(), body })).etag
      }
      const w = parsePct(warn)!
      const s = parsePct(stop)!
      const r = await dev.api.startCard(project.id, card.id, {
        kind,
        worktree: ownTree,
        warn_pct: w !== defaults.warn ? w : undefined,
        stop_pct: s !== defaults.stop ? s : undefined,
      })
      onsaved(r.card)
      app.route = { name: 'session', device: dev.url, id: r.session.id }
    })
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && onclose()} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet surface" role="dialog" aria-label={card ? 'Card' : 'New card'}>
  <header>
    <div class="tabs" role="radiogroup" aria-label="Column">
      {#each columns as c (c.status)}
        <button role="radio" aria-checked={status === c.status} class:sel={status === c.status} onclick={() => (status = c.status)}>
          {c.label}
        </button>
      {/each}
    </div>
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body">
    <!-- svelte-ignore a11y_autofocus -->
    <input class="field title" placeholder="Title" bind:value={title} maxlength="200" autofocus={!card} />
    <div class="row">
      <Icon name="map" size={15} />
      <input class="field" placeholder="Milestone (optional)" list="milestones" bind:value={milestone} maxlength="200" />
      <datalist id="milestones">
        {#each milestones as m (m)}<option value={m}></option>{/each}
      </datalist>
    </div>
    <textarea class="field" rows="5" placeholder="Notes, acceptance criteria, links" bind:value={body}></textarea>
    {#if card?.branch || card?.device}
      <p class="muted small meta">
        {#if card.branch}<Icon name="git-branch" size={13} /> <span class="mono">{card.branch}</span>{/if}
        {#if card.device}<span>on {card.device}</span>{/if}
      </p>
    {/if}

    {#if card && status !== 'done'}
      <div class="start">
        {#if linked}
          <button
            class="btn"
            onclick={() => (app.route = { name: 'session', device: dev.url, id: linked.id })}
          >
            <Icon name="message-circle" size={16} /> Open its session
          </button>
        {/if}
        <div class="head">
          <Icon name="play" size={15} />
          <span>{linked ? 'Start another session' : 'Start a session on it'}</span>
        </div>
        <div class="choose">
          {#if kinds.length > 1}
            <div class="tabs small-tabs">
              {#each kinds as k (k)}
                <button class:sel={kind === k} onclick={() => (kind = k)}><AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}</button>
              {/each}
            </div>
          {/if}
          <label class="check" class:off={!git} title={git ? '' : 'Only for a project at the top of a git repository'}>
            <input type="checkbox" bind:checked={ownTree} disabled={!git} />
            <span class="box"><Icon name="check" size={13} stroke={2.4} /></span>
            Own worktree
          </label>
        </div>
        <div class="nums">
          <label>Warn at <input class="field" inputmode="decimal" bind:value={warn} /> %</label>
          <label>Stop at <input class="field" inputmode="decimal" bind:value={stop} /> %</label>
        </div>
        <p class="muted small">
          The agent gets the title and notes as its task, and the card moves to Doing.
        </p>
      </div>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    {#if card}
      <button class="btn icon danger" title="Delete card" disabled={busy} onclick={remove}><Icon name="trash-2" size={16} /></button>
    {/if}
    <span class="grow"></span>
    {#if card && status !== 'done'}
      <button class="btn" disabled={busy || !title.trim() || !kind || parsePct(warn) === null || parsePct(stop) === null} onclick={begin}>
        <AgentIcon kind={kind} size={14} /> Start {kindLabel[kind] ?? kind}
      </button>
    {/if}
    <button class="btn primary" disabled={busy || !title.trim() || !changed} onclick={save}>{card ? 'Save' : 'Add card'}</button>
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
    top: 8vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(540px, calc(100vw - 24px));
    max-height: 86vh;
    overflow-y: auto;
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
    gap: 8px;
    padding: 14px 12px 6px 16px;
  }
  .tabs {
    display: inline-flex;
    gap: 2px;
    padding: 3px;
    border-radius: 999px;
    background: var(--bg-hover);
    overflow-x: auto;
  }
  .tabs button {
    padding: 6px 12px;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
    white-space: nowrap;
  }
  .tabs button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 var(--stroke) var(--ink);
  }
  .small-tabs button {
    padding: 4px 10px;
    font-size: 13px;
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 8px 20px 4px;
  }
  .title {
    font-weight: 700;
    font-size: 16px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--fg-soft);
  }
  .row .field {
    flex: 1;
    height: 34px;
  }
  textarea.field {
    height: auto;
    padding: 10px 14px;
    resize: vertical;
    min-height: 96px;
    font: inherit;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .start {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-top: 6px;
    padding-top: 12px;
    border-top: 1px solid var(--line);
  }
  .start > .btn {
    align-self: flex-start;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 700;
  }
  .choose {
    display: flex;
    align-items: center;
    gap: 14px;
    flex-wrap: wrap;
  }
  .small-tabs button {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 650;
    color: var(--fg-soft);
    cursor: pointer;
  }
  .check.off {
    opacity: 0.5;
    cursor: default;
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
  .nums {
    display: flex;
    gap: 16px;
    flex-wrap: wrap;
  }
  .nums label {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .nums .field {
    width: 64px;
    height: 32px;
    text-align: right;
  }
  .small {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.45;
  }
  .error {
    margin: 0;
    color: var(--red);
    font-size: 13px;
  }
  footer {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 38px;
  }
  .grow {
    flex: 1;
  }
</style>
