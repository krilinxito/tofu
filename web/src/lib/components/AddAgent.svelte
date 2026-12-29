<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { hasReader, kindLabel } from '../sessions'
  import type { Agent, Budget, Project } from '../types'
  import { parsePct, validWorktree, worktreeSlug } from '../usage'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import Icon from './Icon.svelte'

  // A new agent in a session: what to do, where (its own worktree, so
  // parallel agents don't step on each other) and how much of the 5-hour
  // window it may use.
  let {
    dev,
    session,
    project,
    kind = $bindable(),
    onclose,
    ondone,
  }: { dev: Dev; session: string; project: string; kind: string; onclose: () => void; ondone: (a: Agent) => void } = $props()

  let task = $state('')
  let model = $state('')
  let effort = $state('')
  let mode = $state('')
  let ownTree = $state(false)
  let tree = $state('')
  let treeEdited = $state(false)
  let warn = $state('')
  let stop = $state('')
  let busy = $state(false)
  let error = $state('')
  let defaults = $state<Budget | null>(null)

  const proj = $derived<Project | undefined>(dev.projects?.find((p) => p.id === project))
  const git = $derived(proj?.vcs === 'git')
  const kinds = $derived((dev.info?.agents ?? []).filter((k) => k !== 'shell'))
  const name = $derived(treeEdited ? tree : worktreeSlug(task))

  $effect(() => {
    app.loadProjects(dev, true).catch(() => {}) // fresh: a folder may have become a git repo
    dev.api
      .settings()
      .then((s) => {
        defaults = s.budget
        warn = String(s.budget.warn_pct)
        stop = String(s.budget.stop_pct)
      })
      .catch(() => {})
  })

  const hasBudget = $derived(hasReader(kind))
  const bad = $derived(
    (ownTree && !validWorktree(name)) || (hasBudget && (parsePct(warn) === null || parsePct(stop) === null)),
  )

  async function add() {
    busy = true
    error = ''
    try {
      const w = hasBudget ? parsePct(warn)! : undefined
      const s = hasBudget ? parsePct(stop)! : undefined
      const a = await dev.api.addAgent(session, {
        kind,
        model: model || undefined,
        effort: effort || undefined,
        mode: mode || undefined,
        task: task.trim() || undefined,
        worktree: ownTree ? name : undefined,
        // Only what differs from the defaults is the agent's own.
        warn_pct: hasBudget && w !== defaults?.warn_pct ? w : undefined,
        stop_pct: hasBudget && s !== defaults?.stop_pct ? s : undefined,
      })
      ondone(a)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
</script>

<svelte:window onkeydown={(e) => !e.defaultPrevented && e.key === 'Escape' && onclose()} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet surface" role="dialog" aria-label="Add agent">
  <header>
    <div class="tabs">
      {#each kinds as k (k)}
        <button class:sel={kind === k} onclick={() => (kind = k)}><AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}</button>
      {/each}
    </div>
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body scroll">
    <!-- svelte-ignore a11y_autofocus -->
    <textarea
      class="field"
      rows="3"
      placeholder="What should it do? (optional: it's sent as its first message)"
      bind:value={task}
      autofocus
    ></textarea>

    <AgentSpec {dev} {kind} bind:model bind:effort bind:mode />

    <label class="check" class:off={!git} title={git ? '' : 'Only for a project at the top of a git repository'}>
      <input type="checkbox" bind:checked={ownTree} disabled={!git} />
      <span class="box"><Icon name="check" size={13} stroke={2.4} /></span>
      <Icon name="git-branch" size={15} />
      Work in its own worktree
    </label>
    {#if ownTree}
      <div class="tree">
        <span class="muted mono">tofu/</span>
        <input
          class="field mono"
          value={name}
          oninput={(e) => {
            tree = e.currentTarget.value
            treeEdited = true
          }}
        />
      </div>
      <p class="muted small">
        A copy of the project on its own branch, in <span class="mono">.tofu/worktrees/{name}</span>, so agents working at
        the same time don't change the same files.
      </p>
    {/if}

    {#if hasBudget}
      <div class="budget">
        <Icon name="gauge" size={15} />
        <span>Budget, in % of your 5-hour window</span>
      </div>
      <div class="nums">
        <label>Warn me at <input class="field" inputmode="decimal" bind:value={warn} /> %</label>
        <label>Stop it at <input class="field" inputmode="decimal" bind:value={stop} /> %</label>
      </div>
      <p class="muted small">
        Split the window between the agents you run at once, so none of them uses it all and leaves the others half done.
        0 turns one off.
      </p>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    <button class="btn primary" disabled={busy || bad || !kind} onclick={add}>
      {busy ? 'Starting…' : `Add ${kindLabel[kind] ?? kind}`}
    </button>
  </footer>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: var(--z-sheet, 120);
  }
  .sheet {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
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
    max-width: calc(100% - 40px);
    overflow-x: auto;
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 11px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--fg-soft);
    font-weight: 700;
    white-space: nowrap;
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
  textarea.field {
    height: auto;
    padding: 10px 14px;
    resize: vertical;
    min-height: 74px;
    font: inherit;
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
  .tree {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .tree .field {
    flex: 1;
  }
  .budget {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 6px;
    font-weight: 700;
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
    flex: none;
    display: flex;
    justify-content: flex-end;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 38px;
  }
</style>
