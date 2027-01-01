<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import type { Daemon } from '../api'
  import { canClearForRewind } from '../checkpoints'
  import type { Agent, Checkpoint, CheckpointPreview, CheckpointRestoreResult } from '../types'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'

  // Confirmation & live diff preview before rewinding files to a checkpoint (ADR 0055).
  let {
    api,
    session,
    agent,
    checkpoint,
    messageText = '',
    onclose,
    onrestored,
  }: {
    api: Daemon
    session: string
    agent: Agent
    checkpoint: Checkpoint
    messageText?: string
    onclose: () => void
    onrestored: (res: CheckpointRestoreResult, prefillText: string) => void
  } = $props()

  let preview = $state.raw<CheckpointPreview | null>(null)
  let loading = $state(true)
  let restoring = $state(false)
  let error = $state('')
  let prefill = $state(untrack(() => Boolean(messageText && agent.state !== 'ended')))
  let clearContext = $state(false)

  const canClear = $derived(canClearForRewind(agent))
  const isBusy = $derived(agent.state === 'working' || agent.state === 'starting' || agent.state === 'needs_input')
  const titleText = $derived(
    checkpoint.kind === 'backup'
      ? 'Restore saved backup?'
      : checkpoint.kind === 'manual'
        ? 'Restore manual checkpoint?'
        : 'Restore files to before this message?',
  )

  onMount(() => {
    let alive = true
    api
      .previewCheckpoint(session, agent.id, checkpoint.id)
      .then((res) => {
        if (alive) preview = res
      })
      .catch((e) => {
        if (alive) error = e instanceof Error ? e.message : String(e)
      })
      .finally(() => {
        if (alive) loading = false
      })
    return () => {
      alive = false
    }
  })

  async function confirmRestore() {
    if (restoring || isBusy) return
    restoring = true
    error = ''
    try {
      const res = await api.restoreCheckpoint(session, agent.id, checkpoint.id, clearContext && canClear)
      onrestored(res, prefill ? messageText : '')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      restoring = false
    }
  }

  function statusLetter(status: string): string {
    switch (status) {
      case 'added':
        return 'A'
      case 'deleted':
        return 'D'
      default:
        return 'M'
    }
  }
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && !restoring && onclose()} />

<div class="backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && !restoring && onclose()}>
  <div class="sheet surface" role="dialog" aria-modal="true" aria-label={titleText}>
    <header class="head">
      <h3 class="title">{titleText}</h3>
      <button type="button" class="btn icon" title="Close" disabled={restoring} onclick={onclose}>
        <Icon name="x" size={15} />
      </button>
    </header>

    <div class="body scroll">
      {#if checkpoint.prompt}
        <p class="prompt-preview">{checkpoint.prompt.slice(0, 180)}{checkpoint.prompt.length > 180 ? '…' : ''}</p>
      {/if}

      {#if isBusy}
        <div class="notice warn" role="alert">
          <Icon name="triangle-alert" size={15} />
          <span>Wait for this agent to finish or stop its turn before restoring files.</span>
        </div>
      {/if}

      {#if error}
        <div class="notice err" role="alert">
          <Icon name="triangle-alert" size={15} />
          <span>{error}</span>
        </div>
      {/if}

      {#if loading}
        <div class="center"><Loading size={28} text="Checking what will change…" /></div>
      {:else if preview}
        {#if preview.files.length === 0}
          <p class="muted small">Working tree already matches this checkpoint. No files need to change.</p>
        {:else}
          <div class="files-box">
            <div class="files-head">
              <strong>{preview.files.length} file{preview.files.length === 1 ? '' : 's'} will change</strong>
              {#if checkpoint.worktree}
                <span class="mono muted small">{checkpoint.worktree}</span>
              {/if}
            </div>
            <ul class="file-list mono">
              {#each preview.files as f (f.path)}
                <li>
                  <span class="st st-{f.status}">{statusLetter(f.status)}</span>
                  <span class="fp">{f.path}</span>
                  {#if f.added > 0}<span class="add">+{f.added}</span>{/if}
                  {#if f.deleted > 0}<span class="del">-{f.deleted}</span>{/if}
                </li>
              {/each}
            </ul>
            {#if preview.diff}
              <details class="diff-fold">
                <summary>Show patch preview</summary>
                <pre class="patch mono scroll">{preview.diff}</pre>
              </details>
            {/if}
          </div>
        {/if}
      {/if}

      <p class="muted small safe-note">
        Tofu saves a backup checkpoint first so you can undo this. Ignored files (.env, node_modules) and git commits are left alone.
      </p>

      {#if agent.state !== 'ended'}
        <div class="opts">
          {#if messageText}
            <label class="opt">
              <input type="checkbox" bind:checked={prefill} disabled={restoring} />
              <span>Put this message back in the box to edit</span>
            </label>
          {/if}
          {#if canClear}
            <label class="opt">
              <input type="checkbox" bind:checked={clearContext} disabled={restoring} />
              <span>Clear conversation context first (/clear) — earlier chat stays readable in Done</span>
            </label>
          {/if}
        </div>
      {/if}
    </div>

    <footer class="foot">
      <button type="button" class="btn" disabled={restoring} onclick={onclose}>Cancel</button>
      <button type="button" class="btn primary" disabled={loading || restoring || isBusy} onclick={confirmRestore}>
        <Icon name="rotate-ccw" size={14} />
        <span>{restoring ? 'Restoring…' : clearContext && canClear ? 'Restore & clear' : 'Restore files'}</span>
      </button>
    </footer>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: var(--z-dialog, 200);
    display: grid;
    place-items: center;
    padding: 16px;
    background: rgba(15, 16, 20, 0.45);
  }
  .sheet {
    display: flex;
    flex-direction: column;
    width: min(540px, 100%);
    max-height: min(82vh, 660px);
    border-radius: 10px;
    overflow: hidden;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 12px 14px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .head h3 {
    margin: 0;
    font-size: 16px;
  }
  .body {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 14px;
  }
  .prompt-preview {
    margin: 0;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-side);
    font-size: 12.5px;
    color: var(--fg-soft);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .notice {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 10px;
    border-radius: 6px;
    font-size: 12.5px;
  }
  .notice :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .notice.warn {
    background: color-mix(in srgb, var(--amber) 14%, var(--bg));
    color: var(--fg);
  }
  .notice.err {
    background: color-mix(in srgb, var(--red) 12%, var(--bg));
    color: var(--red);
  }
  .center {
    padding: 20px 0;
  }
  .files-box {
    display: flex;
    flex-direction: column;
    gap: 6px;
    border: 1px solid var(--line);
    border-radius: 6px;
    padding: 10px;
    background: var(--bg);
  }
  .files-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 12.5px;
  }
  .file-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    max-height: 180px;
    overflow-y: auto;
    font-size: 12px;
  }
  .file-list li {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .fp {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .st {
    display: inline-grid;
    place-items: center;
    width: 16px;
    height: 16px;
    border-radius: 3px;
    font-size: 10.5px;
    font-weight: 800;
    background: var(--bg-hover);
    color: var(--fg-soft);
    flex: none;
  }
  .st-added {
    background: color-mix(in srgb, var(--green) 18%, transparent);
    color: var(--green);
  }
  .st-deleted {
    background: color-mix(in srgb, var(--red) 18%, transparent);
    color: var(--red);
  }
  .st-modified {
    background: color-mix(in srgb, var(--amber) 18%, transparent);
    color: var(--amber);
  }
  .add {
    color: var(--green);
    font-variant-numeric: tabular-nums;
  }
  .del {
    color: var(--red);
    font-variant-numeric: tabular-nums;
  }
  .diff-fold summary {
    cursor: pointer;
    font-size: 12px;
    font-weight: 600;
    color: var(--fg-soft);
    user-select: none;
  }
  .patch {
    margin: 6px 0 0;
    padding: 8px;
    max-height: 200px;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg-side);
    font-size: 11.5px;
    line-height: 1.45;
  }
  .safe-note {
    margin: 0;
    line-height: 1.45;
  }
  .opts {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-top: 2px;
  }
  .opt {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    font-size: 13px;
    cursor: pointer;
  }
  .opt input {
    margin-top: 3px;
  }
  .foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 14px;
    border-top: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .small {
    font-size: 12px;
  }
</style>
