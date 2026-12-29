<script lang="ts">
  import { untrack } from 'svelte'
  import type { Daemon } from '../api'
  import { dialog } from '../dialog.svelte'
  import { roleSlug } from '../team'
  import type { CheckInfo, CheckResult, CheckSuiteReport, Memory, Spec, TeamMessage } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // Project Memory (Engram v2 SQLite FTS5 upsert), Lightweight SDD Specs
  // (.tofu/specs/), and Async Team Mailbox drawer (ADR 0031, ADR 0033).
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

  function specTemplate(slug: string): string {
    const title = slug
      ? slug
          .split('-')
          .map((w) => (w ? w[0].toUpperCase() + w.slice(1) : ''))
          .join(' ')
      : 'Feature Spec'
    return `# ${title}\n\nStatus: draft\n\n## Goal\n- \n\n## Out of Scope\n- \n\n## Contracts & Files\n- \n\n## Verification Criteria\n- \n`
  }

  let tab = $state<'memory' | 'specs' | 'checks' | 'mailbox'>('memory')
  let q = $state('')
  let topic = $state('')
  let memories = $state<Memory[]>([])
  let specs = $state<Spec[]>([])
  let checks = $state<CheckInfo[]>([])
  let checkReport = $state<CheckSuiteReport | null>(null)
  let runningChecks = $state(false)
  let openCheckTail = $state<Record<string, boolean>>({})
  let editingCheck = $state(false)
  let checkName = $state('')
  let checkBody = $state('')
  let checkExisting = $state(false)
  let messages = $state<TeamMessage[]>([])
  let loading = $state(false)
  let error = $state('')

  // Add / upsert memory form
  let adding = $state(false)
  let newTopic = $state('design')
  let newKey = $state('')
  let newTitle = $state('')
  let newBody = $state('')

  // Add / edit spec form
  let editingSpec = $state(false)
  let specSlug = $state('')
  let specBody = $state('')
  let specExisting = $state(false)
  let openSpec = $state('')

  // Add mailbox message form
  let msgTo = $state('all')
  let msgBody = $state('')

  let memSeq = 0
  let specSeq = 0
  let checkSeq = 0
  let msgSeq = 0

  async function loadMemories(silent = false) {
    const seq = ++memSeq
    const p = project
    if (!silent) loading = true
    error = ''
    try {
      const rows = await api.memories(p, { q: q.trim() || undefined, topic: topic || undefined, limit: 60 })
      if (seq === memSeq && p === project) memories = rows
    } catch (e) {
      if (seq === memSeq && !silent) error = e instanceof Error ? e.message : String(e)
    } finally {
      if (seq === memSeq && !silent) loading = false
    }
  }

  async function loadSpecs(silent = false) {
    const seq = ++specSeq
    const p = project
    if (!silent) loading = true
    error = ''
    try {
      const rows = await api.specs(p)
      if (seq === specSeq && p === project) specs = rows
    } catch (e) {
      if (seq === specSeq && !silent) error = e instanceof Error ? e.message : String(e)
    } finally {
      if (seq === specSeq && !silent) loading = false
    }
  }

  async function loadChecks(silent = false) {
    const seq = ++checkSeq
    const p = project
    if (!silent) loading = true
    error = ''
    try {
      const rows = await api.checks(p)
      if (seq === checkSeq && p === project) checks = rows
    } catch (e) {
      if (seq === checkSeq && !silent) error = e instanceof Error ? e.message : String(e)
    } finally {
      if (seq === checkSeq && !silent) loading = false
    }
  }

  async function runProjectChecks(onlyName?: string) {
    if (runningChecks) return
    runningChecks = true
    error = ''
    try {
      const rep = await api.runChecks(project, onlyName)
      if (onlyName && checkReport) {
        const merged = checkReport.checks.filter((x) => x.name !== onlyName)
        merged.push(...rep.checks)
        checkReport = { passed: merged.every((x) => x.passed), duration_ms: rep.duration_ms, checks: merged }
      } else {
        checkReport = rep
      }
      for (const r of rep.checks) {
        if (!r.passed && r.tail) openCheckTail[r.name] = true
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      runningChecks = false
    }
  }

  function startNewCheck() {
    checkName = '01-test.sh'
    checkBody = '#!/usr/bin/env bash\nset -euo pipefail\n\n# Add your deterministic test or lint command here\n'
    checkExisting = false
    editingCheck = true
  }

  async function startEditCheck(name: string) {
    error = ''
    try {
      const full = await api.check(project, name)
      checkName = full.name
      checkBody = full.body ?? ''
      checkExisting = true
      editingCheck = true
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function saveCheck() {
    const n = checkName.trim()
    if (!n || !checkBody.trim()) return
    error = ''
    try {
      await api.saveCheck(project, n, checkBody)
      editingCheck = false
      await loadChecks()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function removeCheck(name: string) {
    const ok = await dialog.confirm({
      title: `Delete check "${name}"?`,
      body: `Removes .tofu/checks/${name} from this project.`,
      ok: 'Delete',
      danger: true,
    })
    if (!ok) return
    error = ''
    try {
      await api.deleteCheck(project, name)
      checks = checks.filter((c) => c.name !== name)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  function checkResultFor(name: string): CheckResult | undefined {
    return checkReport?.checks.find((r) => r.name === name)
  }

  async function loadMessages(silent = false) {
    const seq = ++msgSeq
    const s = session
    if (!silent) loading = true
    error = ''
    try {
      const rows = await api.sessionMessages(s)
      if (seq === msgSeq && s === session) messages = rows
    } catch (e) {
      if (seq === msgSeq && !silent) error = e instanceof Error ? e.message : String(e)
    } finally {
      if (seq === msgSeq && !silent) loading = false
    }
  }

  // Pre-load counts for Specs, Checks & Mailbox on open / project or session change.
  $effect(() => {
    void project
    checkReport = null
    untrack(() => {
      loadSpecs(true)
      loadChecks(true)
    })
  })
  $effect(() => {
    void session
    untrack(() => loadMessages(true))
  })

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
    void project
    if (tab === 'specs') untrack(() => loadSpecs())
    if (tab === 'checks') untrack(() => loadChecks())
  })

  $effect(() => {
    void session
    if (tab !== 'mailbox') return
    untrack(() => loadMessages())
    const t = window.setInterval(() => {
      if (!document.hidden) loadMessages(true)
    }, 5000)
    return () => clearInterval(t)
  })

  async function saveMemory() {
    if (!newTitle.trim() || !newBody.trim()) return
    error = ''
    try {
      await api.addMemory(project, {
        topic: newTopic,
        key: newKey.trim() || undefined,
        title: newTitle.trim(),
        body: newBody.trim(),
      })
      newKey = ''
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

  function startNewSpec() {
    specSlug = ''
    specBody = specTemplate('')
    specExisting = false
    editingSpec = true
  }

  function startEditSpec(sp: Spec) {
    specSlug = sp.slug
    specBody = sp.body
    specExisting = true
    editingSpec = true
  }

  async function saveSpec() {
    const slug = roleSlug(specSlug)
    if (!slug) {
      error = 'Give the spec a short slug (lowercase letters, digits, -).'
      return
    }
    if (!specBody.trim()) return
    error = ''
    try {
      const saved = await api.saveSpec(project, slug, specBody.trim() + '\n')
      editingSpec = false
      openSpec = saved.slug
      await loadSpecs()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  async function removeSpec(slug: string) {
    const ok = await dialog.confirm({
      title: `Delete spec “${slug}”?`,
      body: `Removes .tofu/specs/${slug}.md from this project.`,
      ok: 'Delete',
      danger: true,
    })
    if (!ok) return
    error = ''
    try {
      await api.deleteSpec(project, slug)
      specs = specs.filter((x) => x.slug !== slug)
      if (openSpec === slug) openSpec = ''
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
      <button class:on={tab === 'specs'} onclick={() => (tab = 'specs')}>
        <Icon name="file-text" size={14} />Specs {#if specs.length}<span class="cnt">{specs.length}</span>{/if}
      </button>
      <button class:on={tab === 'checks'} onclick={() => (tab = 'checks')}>
        <Icon name="check" size={14} />Checks {#if checks.length}<span class="cnt">{checks.length}</span>{/if}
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
          <Icon name={adding ? 'minus' : 'plus'} size={13} />{adding ? 'Cancel' : 'Add / upsert'}
        </button>
        {#if onSaveAndClear}
          <button
            class="btn small-btn outline"
            title="Ask the active agent to upsert key decisions to tofu mem so you can safely /clear context"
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
          <input class="field grow mono" placeholder="Key (optional, e.g. auth/jwt)" bind:value={newKey} />
        </div>
        <input class="field" placeholder="Title (e.g. Jump physics)" bind:value={newTitle} />
        <textarea class="field" rows="3" placeholder="Concise decision, contract, or asset path (~100 tokens)…" bind:value={newBody}></textarea>
        <button class="btn primary small-btn" type="submit" disabled={!newTitle.trim() || !newBody.trim()}>
          {newKey.trim() ? 'Upsert memory' : 'Save memory'}
        </button>
      </form>
    {/if}

    <div class="list scroll">
      {#if loading && !memories.length}
        <p class="muted empty">Searching…</p>
      {:else if !memories.length}
        <div class="empty-cat">
          <Cat mood="reading" size={64} />
          <p class="muted empty">
            No memories saved yet. Agents can upsert with <code>tofu mem add --key &lt;slug&gt;</code> or use <code>tofu mcp</code>.
          </p>
        </div>
      {:else}
        {#each memories as m (m.id)}
          <article class="card">
            <div class="chead">
              <span class="tag">{m.topic}</span>
              <strong class="ctitle">{m.title}</strong>
              {#if (m.revisions ?? 1) > 1}<span class="rev mono" title="{m.revisions} revisions">r{m.revisions}</span>{/if}
              <button class="del" title="Delete memory" onclick={() => removeMemory(m.id)}><Icon name="trash-2" size={12} /></button>
            </div>
            {#if m.key}
              <span class="mkey mono">{m.key}</span>
            {/if}
            <p class="cbody">{m.body}</p>
            <span class="muted meta mono">{m.id} · by {m.author}</span>
          </article>
        {/each}
      {/if}
    </div>
  {:else if tab === 'specs'}
    <div class="controls">
      <div class="actions">
        <button class="btn small-btn" onclick={() => (editingSpec ? (editingSpec = false) : startNewSpec())}>
          <Icon name={editingSpec ? 'minus' : 'plus'} size={13} />{editingSpec ? 'Cancel' : 'New spec'}
        </button>
        <span class="muted small-hint mono">.tofu/specs/</span>
      </div>
    </div>

    {#if editingSpec}
      <form class="add-form" onsubmit={(e) => (e.preventDefault(), saveSpec())}>
        <input
          class="field mono"
          placeholder="Slug (e.g. auth-refresh)"
          disabled={specExisting}
          bind:value={specSlug}
        />
        <textarea class="field mono spec-ta" rows="10" bind:value={specBody}></textarea>
        <button class="btn primary small-btn" type="submit" disabled={!roleSlug(specSlug) || !specBody.trim()}>
          {specExisting ? 'Update spec' : 'Save spec'}
        </button>
      </form>
    {/if}

    <div class="list scroll">
      {#if loading && !specs.length}
        <p class="muted empty">Loading specs…</p>
      {:else if !specs.length}
        <div class="empty-cat">
          <Cat mood="reading" size={64} />
          <p class="muted empty">
            Specs define what to build (.tofu/specs/). Put binary pass/fail guardrails in Checks.
          </p>
        </div>
      {:else}
        {#each specs as sp (sp.slug)}
          {@const expanded = openSpec === sp.slug}
          <article class="card">
            <div class="chead">
              <span class="tag st-{sp.status}">{sp.status || 'draft'}</span>
              <button class="spec-toggle" onclick={() => (openSpec = expanded ? '' : sp.slug)}>
                <strong class="ctitle">{sp.title || sp.slug}</strong>
              </button>
              <button class="del" title="Edit spec" onclick={() => startEditSpec(sp)}><Icon name="pencil" size={12} /></button>
              <button class="del" title="Delete spec" onclick={() => removeSpec(sp.slug)}><Icon name="trash-2" size={12} /></button>
            </div>
            <span class="muted meta mono">.tofu/specs/{sp.slug}.md</span>
            {#if expanded}
              <pre class="spec-body">{sp.body}</pre>
            {/if}
          </article>
        {/each}
      {/if}
    </div>
  {:else if tab === 'checks'}
    <div class="controls">
      <div class="actions">
        <button class="btn primary small-btn" disabled={runningChecks || !checks.length} onclick={() => runProjectChecks()}>
          <Icon name="play" size={12} />{runningChecks ? 'Running…' : 'Run checks'}
        </button>
        <button class="btn small-btn" onclick={() => (editingCheck ? (editingCheck = false) : startNewCheck())}>
          <Icon name={editingCheck ? 'minus' : 'plus'} size={13} />{editingCheck ? 'Cancel' : 'Add check'}
        </button>
        <span class="muted small-hint mono">.tofu/checks/</span>
      </div>
    </div>

    {#if editingCheck}
      <form class="add-form" onsubmit={(e) => (e.preventDefault(), saveCheck())}>
        <input
          class="field mono"
          placeholder="01-tests.sh (.sh, .ps1, .py, .js)"
          disabled={checkExisting}
          bind:value={checkName}
        />
        <textarea class="field mono spec-ta" rows="8" bind:value={checkBody}></textarea>
        <button class="btn primary small-btn" type="submit" disabled={!checkName.trim() || !checkBody.trim()}>
          {checkExisting ? 'Update check' : 'Save check'}
        </button>
      </form>
    {/if}

    <div class="list scroll">
      {#if loading && !checks.length}
        <p class="muted empty">Loading checks…</p>
      {:else if !checks.length}
        <div class="empty-cat">
          <Cat mood="coding" size={64} />
          <p class="muted empty">
            No scripts in <code>.tofu/checks/</code> yet. Scripts here run at 0 tokens automatically on <code>task_done</code>, <code>team merge</code>, and wake-gate crons.
          </p>
        </div>
      {:else}
        {#each checks as ch (ch.name)}
          {@const res = checkResultFor(ch.name)}
          <article class="card">
            <div class="chead">
              {#if res}
                <span class="chk-dot" class:ok={res.passed} class:bad={!res.passed}></span>
              {/if}
              <strong class="ctitle mono">{ch.name}</strong>
              <span class="muted meta mono">{res ? `${res.duration_ms}ms` : `${ch.timeout_sec}s max`}</span>
              <button class="del" title="Run this check (0 tokens)" disabled={runningChecks} onclick={() => runProjectChecks(ch.name)}>
                <Icon name="play" size={12} />
              </button>
              <button class="del" title="Edit script" onclick={() => startEditCheck(ch.name)}>
                <Icon name="pencil" size={12} />
              </button>
              <button class="del" title="Delete check" onclick={() => removeCheck(ch.name)}>
                <Icon name="trash-2" size={12} />
              </button>
            </div>
            {#if res}
              <div class="chk-res-row">
                <span class="meta" class:chk-ok={res.passed} class:chk-bad={!res.passed}>
                  {res.passed ? 'Passed' : `Failed (exit ${res.exit_code})`}
                </span>
                {#if res.tail}
                  <button
                    type="button"
                    class="spec-toggle meta mono muted"
                    onclick={() => (openCheckTail[ch.name] = !openCheckTail[ch.name])}
                  >
                    {openCheckTail[ch.name] ? 'Hide output' : 'Show output'}
                  </button>
                {/if}
              </div>
              {#if openCheckTail[ch.name] && res.tail}
                <pre class="spec-body">{res.tail}</pre>
              {/if}
            {/if}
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
    container-type: inline-size;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 4px;
    padding: 8px 8px 8px 10px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .head > :global(.btn.icon) {
    flex-shrink: 0;
  }
  .tabs {
    display: flex;
    gap: 2px;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 30px;
    padding: 0 6px;
    border: 0;
    border-bottom: 2px solid transparent;
    border-radius: 6px 6px 0 0;
    background: none;
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 750;
    white-space: nowrap;
  }
  @container (max-width: 370px) {
    .tabs button :global(svg) {
      display: none;
    }
  }
  .tabs button:hover {
    color: var(--fg);
  }
  .tabs button.on {
    border-bottom-color: var(--ink);
    color: var(--fg);
  }
  .cnt {
    font-size: 10.5px;
    padding: 0 5px;
    border-radius: 3px;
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
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .small-hint {
    font-size: 11px;
    margin-left: auto;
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
    flex: none;
  }
  .tag.st-draft {
    border-color: color-mix(in srgb, var(--amber) 48%, var(--line));
    border-bottom-color: var(--amber);
    background: color-mix(in srgb, var(--amber) 9%, var(--bg-raise));
    color: var(--amber);
  }
  .tag.st-done {
    border-color: color-mix(in srgb, var(--green) 48%, var(--line));
    border-bottom-color: var(--green);
    background: color-mix(in srgb, var(--green) 9%, var(--bg-raise));
    color: var(--green);
  }
  .rev {
    font-size: 10px;
    font-weight: 700;
    padding: 1px 5px;
    border-radius: 3px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg-soft);
    flex: none;
  }
  .mkey {
    align-self: flex-start;
    font-size: 10.5px;
    color: var(--fg-soft);
    padding: 0 5px;
    border-radius: 3px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
  }
  .ctitle {
    flex: 1;
    font-size: 13px;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .spec-toggle {
    flex: 1;
    min-width: 0;
    display: flex;
    text-align: left;
    border: 0;
    background: none;
    color: inherit;
    padding: 0;
    cursor: pointer;
  }
  .spec-ta {
    font-size: 12px;
    line-height: 1.45;
    resize: vertical;
  }
  .spec-body {
    margin: 4px 0 0;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong, var(--line));
    border-radius: 4px;
    background: var(--bg-raise);
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.45;
    white-space: pre-wrap;
    word-break: break-word;
    color: var(--fg-soft);
  }
  .del {
    border: 0;
    background: none;
    color: var(--muted);
    padding: 2px;
    cursor: pointer;
    flex: none;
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
  .chk-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex: none;
  }
  .chk-dot.ok {
    background: var(--green);
  }
  .chk-dot.bad {
    background: var(--red);
  }
  .chk-res-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .chk-ok {
    color: var(--green);
  }
  .chk-bad {
    color: var(--red);
  }
</style>
