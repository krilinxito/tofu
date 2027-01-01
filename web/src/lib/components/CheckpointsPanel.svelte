<script lang="ts">
  import { untrack } from 'svelte'
  import type { Daemon } from '../api'
  import { formatRestoreSummary } from '../checkpoints'
  import { ago } from '../sessions'
  import { app } from '../state.svelte'
  import type { Agent, Checkpoint, CheckpointRestoreResult } from '../types'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'
  import RewindDialog from './RewindDialog.svelte'

  // Per-agent git checkpoint timeline: save manual snapshots and rewind to any
  // earlier turn or automatic backup (ADR 0055).
  let {
    api,
    session,
    agent,
    agentLabel,
    onclose,
    onrestored,
  }: {
    api: Daemon
    session: string
    agent: Agent
    agentLabel: string
    onclose?: () => void
    onrestored?: (res: CheckpointRestoreResult, prefillText: string) => void
  } = $props()

  let items = $state<Checkpoint[]>([])
  let loading = $state(true)
  let saving = $state(false)
  let label = $state('')
  let error = $state('')
  let picked = $state<Checkpoint | null>(null)
  let loadSeq = 0

  async function load(currentApi: Daemon, currentSession: string, currentAgent: string) {
    const seq = ++loadSeq
    loading = true
    error = ''
    try {
      const list = await currentApi.checkpoints(currentSession, currentAgent)
      if (seq !== loadSeq) return
      items = list
    } catch (e) {
      if (seq !== loadSeq) return
      error = e instanceof Error ? e.message : String(e)
      items = []
    } finally {
      if (seq === loadSeq) loading = false
    }
  }

  $effect(() => {
    const a = api
    const s = session
    const id = agent.id
    void agent.updated_at
    untrack(() => load(a, s, id))
  })

  async function saveManual() {
    if (saving || agent.kind === 'shell') return
    saving = true
    error = ''
    try {
      await api.createCheckpoint(session, agent.id, label.trim() || 'Manual checkpoint')
      label = ''
      await load(api, session, agent.id)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      saving = false
    }
  }

  function handleRestored(res: CheckpointRestoreResult, prefill: string) {
    picked = null
    app.notify(formatRestoreSummary(res), 'happy')
    load(api, session, agent.id)
    onrestored?.(res, prefill)
  }

  function kindLabel(kind: string): string {
    if (kind === 'backup') return 'Backup'
    if (kind === 'manual') return 'Saved'
    return 'Before turn'
  }
</script>

<div class="cp-panel">
  <header class="bar">
    <div class="head-text">
      <strong>Checkpoints</strong>
      <span class="muted small">{agentLabel}</span>
    </div>
    <span class="grow"></span>
    <button type="button" class="btn icon sm" title="Refresh" disabled={loading} onclick={() => load(api, session, agent.id)}>
      <Icon name="refresh-cw" size={14} />
    </button>
    {#if onclose}
      <button type="button" class="btn icon sm" title="Close" onclick={onclose}>
        <Icon name="x" size={15} />
      </button>
    {/if}
  </header>

  {#if agent.kind !== 'shell'}
    <form
      class="save-row"
      onsubmit={(e) => {
        e.preventDefault()
        saveManual()
      }}
    >
      <input
        class="field save-input"
        bind:value={label}
        placeholder="Label for checkpoint…"
        maxlength="120"
        disabled={saving}
      />
      <button type="submit" class="btn primary compact" disabled={saving}>
        {saving ? 'Saving…' : 'Save checkpoint'}
      </button>
    </form>
  {/if}

  {#if error}
    <div class="err-bar" role="alert">{error}</div>
  {/if}

  <div class="list scroll">
    {#if loading && !items.length}
      <div class="empty"><Loading size={28} text="Loading checkpoints…" /></div>
    {:else if !items.length}
      <div class="empty muted">
        <p>No checkpoints yet.</p>
        <p class="small">In git projects, Tofu saves a checkpoint automatically right before each message you send.</p>
      </div>
    {:else}
      {#each items as c (c.id)}
        <div class="cp-row">
          <div class="cp-meta">
            <span class="cp-kind" class:backup={c.kind === 'backup'} class:manual={c.kind === 'manual'}>
              {kindLabel(c.kind)}
            </span>
            {#if c.worktree}<span class="mono muted small">{c.worktree}</span>{/if}
            <span class="grow"></span>
            <span class="muted small">{ago(c.created_at)}</span>
          </div>
          {#if c.prompt}
            <p class="cp-prompt">{c.prompt.slice(0, 140)}{c.prompt.length > 140 ? '…' : ''}</p>
          {/if}
          <div class="cp-foot">
            <span class="mono muted tiny">{c.tree_sha.slice(0, 7)}</span>
            <button type="button" class="btn compact" onclick={() => (picked = c)}>
              <Icon name="rotate-ccw" size={12} />Restore
            </button>
          </div>
        </div>
      {/each}
    {/if}
  </div>
</div>

{#if picked}
  <RewindDialog
    {api}
    {session}
    {agent}
    checkpoint={picked}
    messageText={picked.kind === 'turn' ? (picked.prompt ?? '') : ''}
    onclose={() => (picked = null)}
    onrestored={handleRestored}
  />
{/if}

<style>
  .cp-panel {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    background: var(--bg);
    color: var(--fg);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 40px;
    padding: 0 8px 0 12px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .head-text {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
  }
  .grow {
    flex: 1;
  }
  .save-row {
    display: flex;
    gap: 6px;
    padding: 8px 10px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .save-input {
    flex: 1;
    min-width: 0;
    height: 30px;
    padding: 0 9px;
    font-size: 12.5px;
  }
  .btn.compact {
    height: 30px;
    padding: 0 10px;
    font-size: 12.5px;
  }
  .err-bar {
    padding: 8px 12px;
    font-size: 12.5px;
    color: var(--red);
    border-bottom: 1px solid var(--line);
    background: color-mix(in srgb, var(--red) 10%, var(--bg));
  }
  .list {
    flex: 1;
    min-height: 0;
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .empty {
    padding: 28px 14px;
    text-align: center;
    font-size: 13px;
  }
  .empty p {
    margin: 4px 0;
  }
  .cp-row {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 9px 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-raise);
  }
  .cp-meta {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .cp-kind {
    font-size: 11.5px;
    font-weight: 700;
    color: var(--fg-soft);
  }
  .cp-kind.backup {
    color: var(--amber);
  }
  .cp-kind.manual {
    color: var(--blue);
  }
  .cp-prompt {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.4;
    color: var(--fg);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .cp-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .small {
    font-size: 12px;
  }
  .tiny {
    font-size: 11px;
  }
</style>
