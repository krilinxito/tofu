<script lang="ts">
  import { untrack } from 'svelte'
  import type { Daemon } from '../api'
  import type { Memory, TeamMessage } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // Project Memory (SQLite FTS5) + Async Team Mailbox drawer (ADR 0031).
  let {
    api,
    project,
    session,
    roles = [],
    onSaveAndClear,
    onclose,
  }: {
    api: Daemon
    project: string
    session: string
    roles?: string[]
    onSaveAndClear?: () => void
    onclose: () => void
  } = $props()

  const TOPICS = ['', 'design', 'arch', 'contract', 'asset', 'bug', 'general']

  let tab = $state<'memory' | 'mailbox'>('memory')
  let q = $state('')
  let topic = $state('')
  let memories = $state<Memory[]>([])
  let messages = $state<TeamMessage[]>([])
  let loading = $state(false)
  let error = $state('')

  // Add memory form
  let adding = $state(false)
  let newTopic = $state('design')
  let newTitle = $state('')
  let newBody = $state('')

  // Add mailbox message form
  let msgTo = $state('all')
  let msgBody = $state('')

  async function loadMemories() {
    loading = true
    error = ''
    try {
      memories = await api.memories(project, { q: q.trim() || undefined, topic: topic || undefined, limit: 60 })
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      loading = false
    }
  }

  async function loadMessages() {
    loading = true
    error = ''
    try {
      messages = await api.sessionMessages(session)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      loading = false
    }
  }

  $effect(() => {
    void project
    void q
    void topic
    if (tab === 'memory') {
      const t = window.setTimeout(() => untrack(() => loadMemories()), 120)
      return () => clearTimeout(t)
    }
  })

  $effect(() => {
    void session
    if (tab === 'mailbox') untrack(() => loadMessages())
  })

  async function saveMemory() {
    if (!newTitle.trim() || !newBody.trim()) return
    error = ''
    try {
      await api.addMemory(project, { topic: newTopic, title: newTitle.trim(), body: newBody.trim() })
      newTitle = ''
      newBody = ''
      adding = false
      await loadMemories()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function removeMemory(id: string) {
    error = ''
    try {
      await api.deleteMemory(project, id)
      memories = memories.filter((m) => m.id !== id)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function sendMessage() {
    if (!msgBody.trim()) return
    error = ''
    try {
      await api.sendSessionMessage(session, msgTo, msgBody.trim())
      msgBody = ''
      await loadMessages()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
</script>

<div class="mem-panel">
  <div class="head">
    <div class="tabs">
      <button class:on={tab === 'memory'} onclick={() => (tab = 'memory')}>
        <Icon name="map" size={14} />Memory
      </button>
      <button class:on={tab === 'mailbox'} onclick={() => (tab = 'mailbox')}>
        <Icon name="inbox" size={14} />Mailbox {#if messages.length}<span class="cnt">{messages.length}</span>{/if}
      </button>
    </div>
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" size={15} /></button>
  </div>

  {#if error}<p class="error">{error}</p>{/if}

  {#if tab === 'memory'}
    <div class="controls">
      <input class="field search" placeholder="Search project memory (FTS5)…" bind:value={q} />
      <div class="topics">
        {#each TOPICS as t (t)}
          <button class="tchip" class:on={topic === t} onclick={() => (topic = t)}>{t || 'all'}</button>
        {/each}
      </div>
      <div class="actions">
        <button class="btn small-btn" onclick={() => (adding = !adding)}>
          <Icon name={adding ? 'minus' : 'plus'} size={13} />{adding ? 'Cancel' : 'Add decision'}
        </button>
        {#if onSaveAndClear}
          <button
            class="btn small-btn outline"
            title="Ask the active agent to save key decisions to tofu mem so you can safely /clear context"
            onclick={onSaveAndClear}
          >
            <Icon name="eraser" size={13} />Save &amp; /clear
          </button>
        {/if}
      </div>
    </div>

    {#if adding}
      <form class="add-form" onsubmit={(e) => (e.preventDefault(), saveMemory())}>
        <div class="row">
          <select class="field" bind:value={newTopic}>
            {#each TOPICS.filter(Boolean) as t (t)}<option value={t}>{t}</option>{/each}
          </select>
          <input class="field grow" placeholder="Title (e.g. Jump physics)" bind:value={newTitle} />
        </div>
        <textarea class="field" rows="3" placeholder="Concise decision, contract, or asset path (~100 tokens)…" bind:value={newBody}></textarea>
        <button class="btn primary small-btn" type="submit" disabled={!newTitle.trim() || !newBody.trim()}>Save memory</button>
      </form>
    {/if}

    <div class="list scroll">
      {#if loading && !memories.length}
        <p class="muted empty">Searching…</p>
      {:else if !memories.length}
        <div class="empty-cat">
          <Cat mood="reading" size={64} />
          <p class="muted empty">No memories saved for this project yet. Agents can run <code>tofu mem add</code> or use <code>tofu mcp</code>.</p>
        </div>
      {:else}
        {#each memories as m (m.id)}
          <article class="card">
            <div class="chead">
              <span class="tag">{m.topic}</span>
              <strong class="ctitle">{m.title}</strong>
              <button class="del" title="Delete memory" onclick={() => removeMemory(m.id)}><Icon name="trash-2" size={12} /></button>
            </div>
            <p class="cbody">{m.body}</p>
            <span class="muted meta mono">{m.id} · by {m.author}</span>
          </article>
        {/each}
      {/if}
    </div>
  {:else}
    <div class="list scroll">
      {#if !messages.length}
        <div class="empty-cat">
          <Cat mood="conductor" size={64} />
          <p class="muted empty">No async mailbox messages in this session yet. Roles can run <code>tofu team msg &lt;role&gt; "…"</code> without blocking.</p>
        </div>
      {:else}
        {#each messages as msg (msg.id)}
          <article class="card">
            <div class="chead">
              <strong class="ctitle">{msg.from} → {msg.to}</strong>
              <span class="tag">{msg.read_at ? 'read' : 'new'}</span>
            </div>
            <p class="cbody">{msg.body}</p>
          </article>
        {/each}
      {/if}
    </div>
    <form class="mail-form" onsubmit={(e) => (e.preventDefault(), sendMessage())}>
      <select class="field" bind:value={msgTo}>
        <option value="all">To: all roles</option>
        {#each roles as r (r)}<option value={r}>To: {r}</option>{/each}
      </select>
      <div class="row">
        <input class="field grow" placeholder="Drop an async note in the mailbox…" bind:value={msgBody} />
        <button class="btn primary small-btn" type="submit" disabled={!msgBody.trim()}><Icon name="send" size={13} /></button>
      </div>
    </form>
  {/if}
</div>

<style>
  .mem-panel {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 10px 8px 12px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .tabs {
    display: flex;
    gap: 2px;
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 30px;
    padding: 0 10px;
    border: 0;
    border-bottom: 2px solid transparent;
    border-radius: 6px 6px 0 0;
    background: none;
    color: var(--muted);
    font-size: 12.5px;
    font-weight: 750;
  }
  .tabs button:hover {
    color: var(--fg);
  }
  .tabs button.on {
    border-bottom-color: var(--ink);
    color: var(--fg);
  }
  .cnt {
    font-size: 11px;
    padding: 0 5px;
    border-radius: 999px;
    background: var(--bg-hover);
  }
  .controls {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .search {
    height: 32px;
    font-size: 13px;
  }
  .topics {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .tchip {
    height: 22px;
    padding: 0 7px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 11px;
    font-weight: 700;
  }
  .tchip.on {
    border-color: var(--ink);
    background: var(--ink);
    color: var(--bg);
  }
  .actions {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .small-btn {
    height: 28px;
    padding: 0 10px;
    font-size: 12px;
  }
  .add-form,
  .mail-form {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .mail-form {
    border-bottom: 0;
    border-top: 1px solid var(--line);
  }
  .row {
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .grow {
    flex: 1;
    min-width: 0;
  }
  .list {
    flex: 1;
    min-height: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }
  .card {
    padding: 12px 14px;
    border-bottom: 1px solid var(--line);
    background: transparent;
    display: flex;
    flex-direction: column;
    gap: 5px;
    transition: background 0.12s ease;
  }
  .card:hover {
    background: var(--bg-side);
  }
  .chead {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .tag {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--blue) 45%, var(--line));
    border-bottom: 2px solid var(--blue);
    background: color-mix(in srgb, var(--blue) 9%, var(--bg-raise));
    color: var(--blue);
  }
  .ctitle {
    flex: 1;
    font-size: 13px;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .del {
    border: 0;
    background: none;
    color: var(--muted);
    padding: 2px;
    cursor: pointer;
  }
  .del:hover {
    color: var(--red);
  }
  .cbody {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.45;
    color: var(--fg-soft);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .meta {
    font-size: 10.5px;
  }
  .empty-cat {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 6px;
    padding: 18px 8px;
  }
  .empty {
    font-size: 12.5px;
    line-height: 1.5;
    margin: 4px 0;
  }
  .error {
    margin: 0;
    padding: 6px 12px;
    font-size: 12px;
    color: var(--red);
  }
</style>
