<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { ApiError, type Daemon } from '../api'
  import { copyToClipboard } from '../commands'
  import { dialog } from '../dialog.svelte'
  import {
    commentLineOf,
    formatCommentLoc,
    formatDiffReview,
    parseUnifiedDiff,
    snippetForRange,
    type CommentSide,
    type DiffComment,
    type ParsedDiffLine,
  } from '../diffReview'
  import { app } from '../state.svelte'
  import type { DiffFile, DiffResult, Worktree } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'

  export interface ReviewTarget {
    id: string
    label: string
    kind: string
    worktree?: string
    working?: boolean
  }

  // Unified git diff, inline review comments, and worktree merge viewer (ADR 0027, ADR 0055).
  let {
    api,
    project,
    initialWorktree = '',
    initialPath = '',
    targets = [],
    defaultTarget = '',
    onreview,
    onclose,
    onmerged,
  }: {
    api: Daemon
    project: string
    initialWorktree?: string
    initialPath?: string
    targets?: ReviewTarget[]
    defaultTarget?: string
    onreview?: (targetId: string, prompt: string) => Promise<boolean> | boolean
    onclose?: () => void
    onmerged?: () => void
  } = $props()

  let selectedWorktree = $state(untrack(() => initialWorktree))
  let selectedPath = $state(untrack(() => initialPath))
  let removeAfter = $state(false)

  let worktrees = $state<Worktree[]>([])
  let result = $state.raw<DiffResult | null>(null)
  let allFiles = $state.raw<DiffFile[]>([])
  let loading = $state(true)
  let busy = $state(false)
  let sendingReview = $state(false)
  let copiedReview = $state(false)
  let error = $state('')
  let notGit = $state(false)

  // Inline review comments keyed by worktree scope ('' = main checkout).
  let commentsByScope = $state<Record<string, DiffComment[]>>({})
  let nextCommentId = 0
  let draft = $state<{
    file: string
    side: CommentSide
    startLine: number
    endLine: number
    body: string
    editingId?: string
  } | null>(null)
  let draftBox: HTMLTextAreaElement | undefined = $state()
  let pickedTarget = $state('')

  let worktreeSeq = 0
  let diffSeq = 0

  const lines = $derived(parseUnifiedDiff(result?.diff ?? ''))
  const displayFiles = $derived(allFiles.length > 0 ? allFiles : (result?.files ?? []))
  const totalAdded = $derived(displayFiles.reduce((n, f) => n + f.added, 0))
  const totalDeleted = $derived(displayFiles.reduce((n, f) => n + f.deleted, 0))
  const activeWorktree = $derived(worktrees.find((w) => w.name === selectedWorktree) ?? null)
  const untrackedFiles = $derived((result?.files ?? []).filter((f) => f.status === 'untracked'))

  const scopeComments = $derived(commentsByScope[selectedWorktree] ?? [])
  const commentCountsByFile = $derived.by(() => {
    const counts: Record<string, number> = {}
    for (const c of scopeComments) counts[c.file] = (counts[c.file] ?? 0) + 1
    return counts
  })
  const hiddenCommentsCount = $derived(
    selectedPath ? scopeComments.filter((c) => c.file !== selectedPath).length : 0,
  )

  const activeTarget = $derived.by(() => {
    if (!targets.length) return null
    if (pickedTarget) {
      const explicit = targets.find((t) => t.id === pickedTarget)
      if (explicit) return explicit
    }
    if (selectedWorktree) {
      const byWt = targets.find((t) => t.worktree === selectedWorktree)
      if (byWt) return byWt
    }
    if (defaultTarget) {
      const def = targets.find((t) => t.id === defaultTarget)
      if (def) return def
    }
    return targets[0]
  })

  function commentsAfterLine(line: ParsedDiffLine): DiffComment[] {
    const loc = commentLineOf(line)
    if (!loc || !line.file) return []
    return scopeComments.filter(
      (c) => c.file === line.file && c.side === loc.side && Math.max(c.startLine, c.endLine) === loc.line,
    )
  }

  function isDraftAnchor(line: ParsedDiffLine): boolean {
    if (!draft) return false
    const loc = commentLineOf(line)
    if (!loc) return false
    return (
      draft.file === line.file &&
      draft.side === loc.side &&
      Math.max(draft.startLine, draft.endLine) === loc.line
    )
  }

  function isLineInDraft(line: ParsedDiffLine): boolean {
    if (!draft) return false
    const loc = commentLineOf(line)
    if (!loc || draft.file !== line.file || draft.side !== loc.side) return false
    const lo = Math.min(draft.startLine, draft.endLine)
    const hi = Math.max(draft.startLine, draft.endLine)
    return loc.line >= lo && loc.line <= hi
  }

  function hasSavedComment(line: ParsedDiffLine): boolean {
    const loc = commentLineOf(line)
    if (!loc || !line.file) return false
    return scopeComments.some((c) => {
      if (c.file !== line.file || c.side !== loc.side) return false
      const lo = Math.min(c.startLine, c.endLine)
      const hi = Math.max(c.startLine, c.endLine)
      return loc.line >= lo && loc.line <= hi
    })
  }

  async function startComment(line: ParsedDiffLine, shiftKey = false) {
    const loc = commentLineOf(line)
    if (!loc || !line.file) return
    if (shiftKey && draft && draft.file === line.file && draft.side === loc.side) {
      draft = { ...draft, endLine: loc.line }
    } else {
      draft = {
        file: line.file,
        side: loc.side,
        startLine: loc.line,
        endLine: loc.line,
        body: '',
      }
    }
    await tick()
    draftBox?.focus()
  }

  async function editComment(c: DiffComment) {
    draft = {
      file: c.file,
      side: c.side,
      startLine: c.startLine,
      endLine: c.endLine,
      body: c.body,
      editingId: c.id,
    }
    await tick()
    draftBox?.focus()
  }

  function saveDraft() {
    if (!draft) return
    const body = draft.body.trim()
    if (!body) return
    const startLine = Math.min(draft.startLine, draft.endLine)
    const endLine = Math.max(draft.startLine, draft.endLine)
    const snippet = snippetForRange(lines, draft.file, draft.side, startLine, endLine)
    const currentList = commentsByScope[selectedWorktree] ?? []
    if (draft.editingId) {
      commentsByScope = {
        ...commentsByScope,
        [selectedWorktree]: currentList.map((c) =>
          c.id === draft!.editingId ? { ...c, startLine, endLine, snippet: snippet || c.snippet, body } : c,
        ),
      }
    } else {
      const next: DiffComment = {
        id: `c-${++nextCommentId}`,
        file: draft.file,
        side: draft.side,
        startLine,
        endLine,
        snippet,
        body,
      }
      commentsByScope = {
        ...commentsByScope,
        [selectedWorktree]: [...currentList, next],
      }
    }
    draft = null
  }

  function removeComment(id: string) {
    const currentList = commentsByScope[selectedWorktree] ?? []
    commentsByScope = {
      ...commentsByScope,
      [selectedWorktree]: currentList.filter((c) => c.id !== id),
    }
    if (draft?.editingId === id) draft = null
  }

  function clearComments() {
    const next = { ...commentsByScope }
    delete next[selectedWorktree]
    commentsByScope = next
    draft = null
  }

  async function sendReview() {
    if (!scopeComments.length || sendingReview) return
    const prompt = formatDiffReview(scopeComments, {
      branch: result?.branch || (selectedWorktree ? `tofu/${selectedWorktree}` : ''),
      worktree: selectedWorktree || undefined,
    })
    if (!prompt) return
    if (onreview && activeTarget) {
      sendingReview = true
      error = ''
      try {
        const ok = await onreview(activeTarget.id, prompt)
        if (ok) clearComments()
      } catch (e) {
        error = e instanceof Error ? e.message : String(e)
      } finally {
        sendingReview = false
      }
      return
    }
    if (await copyToClipboard(prompt)) {
      copiedReview = true
      setTimeout(() => (copiedReview = false), 1800)
    }
  }

  function statusCode(status: string): string {
    switch (status) {
      case 'added':
        return 'A'
      case 'deleted':
        return 'D'
      case 'renamed':
        return 'R'
      case 'copied':
        return 'C'
      case 'untracked':
        return '?'
      default:
        return 'M'
    }
  }

  async function loadWorktrees(currentApi: Daemon, currentProject: string) {
    const seq = ++worktreeSeq
    try {
      const list = await currentApi.worktrees(currentProject)
      if (seq !== worktreeSeq) return
      worktrees = list
      if (selectedWorktree && !list.some((w) => w.name === selectedWorktree)) {
        selectedWorktree = ''
        selectedPath = ''
        allFiles = []
      }
    } catch {
      if (seq !== worktreeSeq) return
      worktrees = []
    }
  }

  async function loadDiff(currentApi: Daemon, currentProject: string, wt: string, path: string) {
    const seq = ++diffSeq
    loading = true
    error = ''
    notGit = false
    try {
      const res = await currentApi.projectDiff(currentProject, wt, path)
      if (seq !== diffSeq) return
      result = res
      if (!path) {
        allFiles = res.files
      }
    } catch (e) {
      if (seq !== diffSeq) return
      const msg = e instanceof Error ? e.message : String(e)
      if (msg.toLowerCase().includes('not a git repository')) {
        notGit = true
        result = null
        allFiles = []
      } else {
        error = msg
        result = null
      }
    } finally {
      if (seq === diffSeq) loading = false
    }
  }

  // Reload worktrees when api or project changes.
  $effect(() => {
    const a = api
    const p = project
    untrack(() => {
      allFiles = []
      commentsByScope = {}
      draft = null
      loadWorktrees(a, p)
    })
  })

  // Reload diff whenever api, project, worktree, or path filter changes.
  $effect(() => {
    const a = api
    const p = project
    const wt = selectedWorktree
    const path = selectedPath
    untrack(() => {
      loadDiff(a, p, wt, path)
    })
  })

  async function refresh() {
    const tasks: Promise<unknown>[] = [
      loadWorktrees(api, project),
      loadDiff(api, project, selectedWorktree, selectedPath),
    ]
    if (selectedPath) {
      tasks.push(
        api
          .projectDiff(project, selectedWorktree, '')
          .then((res) => {
            allFiles = res.files
          })
          .catch(() => {}),
      )
    }
    await Promise.all(tasks)
  }

  function changeWorktree(wt: string) {
    if (wt === selectedWorktree) return
    selectedWorktree = wt
    selectedPath = ''
    allFiles = []
    draft = null
  }

  function togglePath(path: string) {
    selectedPath = selectedPath === path ? '' : path
    draft = null
  }

  const BLOCKED = 'merge blocked by .tofu/checks/'

  async function mergeSelected() {
    if (!selectedWorktree || busy) return
    const wtName = selectedWorktree
    const branchLabel = activeWorktree?.branch || `tofu/${wtName}`
    const intoLabel = result?.base || 'main'
    const steps = `When it is its turn, Tofu runs the project’s checks on ${branchLabel} together with ${intoLabel}, and merges it if they pass. A conflict or a failure leaves ${intoLabel} as it is.`
    const ok = await dialog.confirm({
      title: `Merge ${branchLabel} into ${intoLabel}?`,
      body: removeAfter ? `${steps} Then the worktree is removed.` : steps,
      ok: 'Merge',
    })
    if (!ok) return

    busy = true
    error = ''
    try {
      const merged = await api.mergeWorktree(project, wtName, removeAfter).catch(async (e) => {
        const why = e instanceof Error ? e.message : String(e)
        if (!why.includes(BLOCKED)) throw e
        const anyway = await dialog.confirm({
          title: 'The checks failed',
          body: `${why.slice(why.indexOf('\n') + 1).slice(-600)}\n\nNothing was merged. You can merge it anyway, without checks.`,
          ok: 'Merge anyway',
          danger: true,
          mood: 'grumpy',
        })
        if (!anyway) throw e
        return api.mergeWorktree(project, wtName, removeAfter, true)
      })
      app.notify(
        removeAfter
          ? `Merged ${merged.branch} into ${merged.into} and removed worktree`
          : `Merged ${merged.branch} into ${merged.into}`,
        'happy',
      )
      if (removeAfter) {
        selectedWorktree = ''
        selectedPath = ''
        allFiles = []
      }
      await loadWorktrees(api, project)
      await loadDiff(api, project, selectedWorktree, selectedPath)
      onmerged?.()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      error = msg
      app.notify(`Merge failed: ${msg}`, 'grumpy')
    } finally {
      busy = false
    }
  }

  async function removeSelected() {
    if (!selectedWorktree || busy) return
    const wtName = selectedWorktree
    const branchLabel = activeWorktree?.branch || `tofu/${wtName}`
    const ok = await dialog.confirm({
      title: `Remove worktree ${branchLabel}?`,
      body: 'Removes the worktree folder and deletes its local branch if clean.',
      ok: 'Remove',
      danger: true,
    })
    if (!ok) return

    busy = true
    error = ''
    try {
      try {
        await api.removeWorktree(project, wtName, false)
      } catch (e) {
        if (e instanceof ApiError && e.status === 409) {
          const force = await dialog.confirm({
            title: `Force remove ${branchLabel}?`,
            body: `${e.message}. Uncommitted changes in this worktree will be permanently lost.`,
            ok: 'Force remove',
            danger: true,
          })
          if (!force) return
          await api.removeWorktree(project, wtName, true)
        } else {
          throw e
        }
      }
      app.notify(`Removed worktree ${branchLabel}`, 'sleepy')
      selectedWorktree = ''
      selectedPath = ''
      allFiles = []
      await loadWorktrees(api, project)
      await loadDiff(api, project, '', '')
      onmerged?.()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      error = msg
      app.notify(`Couldn't remove worktree: ${msg}`, 'grumpy')
    } finally {
      busy = false
    }
  }
</script>

<div class="diff-viewer">
  <header class="toolbar">
    <div class="scope-group">
      <Icon name="git-branch" size={15} />
      <select
        class="field scope-select"
        aria-label="Diff scope"
        value={selectedWorktree}
        disabled={busy}
        onchange={(e) => changeWorktree(e.currentTarget.value)}
      >
        <option value="">
          Main checkout{!selectedWorktree && result?.branch ? ` (${result.branch})` : ''}
        </option>
        {#each worktrees as wt (wt.name)}
          <option value={wt.name}>{wt.branch || `tofu/${wt.name}`}</option>
        {/each}
      </select>

      {#if result && !notGit}
        <span class="branch-meta mono muted">
          {result.branch || 'HEAD'} ← {result.base || 'HEAD'}
        </span>
        {#if loading}<span class="branch-meta muted">Loading…</span>{/if}
      {/if}
    </div>

    <div class="actions">
      {#if selectedWorktree}
        <label class="check-inline" title="Remove worktree after merge">
          <input type="checkbox" bind:checked={removeAfter} disabled={busy} />
          <span class="box"><Icon name="check" size={11} stroke={2.6} /></span>
          <span>Remove after merge</span>
        </label>
        <button class="btn primary compact" disabled={busy || loading} onclick={mergeSelected}>
          <Icon name="git-merge" size={14} />
          <span>Merge into main</span>
        </button>
        <button class="btn danger compact" disabled={busy || loading} onclick={removeSelected}>
          <Icon name="trash-2" size={14} />
          <span>Remove</span>
        </button>
      {/if}

      <button class="btn icon" title="Refresh diff" disabled={loading || busy} onclick={refresh}>
        <Icon name="refresh-cw" size={15} />
      </button>

      {#if onclose}
        <button class="btn icon" title="Close" onclick={onclose}>
          <Icon name="x" size={16} />
        </button>
      {/if}
    </div>
  </header>

  {#if displayFiles.length > 0 && !notGit}
    <div class="files-strip scroll" role="toolbar" aria-label="Changed files">
      <button
        class="pill"
        class:sel={selectedPath === ''}
        onclick={() => ((selectedPath = ''), (draft = null))}
      >
        <span>All files ({displayFiles.length})</span>
        {#if totalAdded > 0}<span class="stat add">+{totalAdded}</span>{/if}
        {#if totalDeleted > 0}<span class="stat del">-{totalDeleted}</span>{/if}
      </button>

      {#each displayFiles as f (f.path)}
        {@const cCount = commentCountsByFile[f.path] ?? 0}
        <button
          class="pill"
          class:sel={selectedPath === f.path}
          title={`${f.status}: ${f.path}`}
          onclick={() => togglePath(f.path)}
        >
          <span class="badge st-{f.status}">{statusCode(f.status)}</span>
          <span class="mono path-label">{f.path}</span>
          {#if f.added > 0}<span class="stat add">+{f.added}</span>{/if}
          {#if f.deleted > 0}<span class="stat del">-{f.deleted}</span>{/if}
          {#if cCount > 0}<span class="c-pill" title={`${cCount} review comment${cCount === 1 ? '' : 's'}`}>{cCount}</span>{/if}
        </button>
      {/each}
    </div>
  {/if}

  {#if error}
    <div class="banner error-banner" role="alert">
      <Icon name="triangle-alert" size={15} />
      <span>{error}</span>
    </div>
  {/if}

  {#if result?.truncated}
    <div class="banner warn-banner">
      <Icon name="triangle-alert" size={15} />
      <span>Diff output was truncated at 512 KB. Click a single file above to inspect it in full.</span>
    </div>
  {/if}

  <div class="content scroll">
    {#if loading && !result}
      <div class="empty">
        <Loading text="Loading diff…" />
      </div>
    {:else if notGit}
      <div class="empty">
        <Cat mood="thinking" size={56} />
        <strong>Not a git repository</strong>
        <p class="muted">Initialize git in this project to inspect diffs and worktree branches.</p>
      </div>
    {:else if lines.length > 0}
      <div class="diff-code mono" class:dimmed={loading} role="region" aria-label="Unified diff">
        {#each lines as line (line.n)}
          {@const loc = commentLineOf(line)}
          {@const savedHere = loc ? commentsAfterLine(line) : []}
          {@const showDraftHere = isDraftAnchor(line)}
          {#if loc && line.file}
            <div
              class="diff-line code-row {line.kind}"
              class:in-range={isLineInDraft(line)}
              class:has-comment={hasSavedComment(line)}
            >
              <button
                type="button"
                class="gutter-btn"
                title={draft && draft.file === line.file && draft.side === loc.side
                  ? 'Click to comment here, or Shift+click to extend range'
                  : 'Comment on this line'}
                onclick={(e) => startComment(line, e.shiftKey)}
              >
                <span class="add-mark" aria-hidden="true"><Icon name="plus" size={11} stroke={2.4} /></span>
                <span class="ln">{line.oldLine ?? ''}</span>
                <span class="ln">{line.newLine ?? ''}</span>
              </button>
              <span class="line-text">{line.text || ' '}</span>
            </div>
          {:else}
            <div class="diff-line {line.kind}">{line.text || ' '}</div>
          {/if}

          {#each savedHere as c (c.id)}
            {#if draft?.editingId !== c.id}
              <div class="inline-note">
                <div class="note-card">
                  <div class="note-head">
                    <span class="note-loc mono">{formatCommentLoc(c)}</span>
                    <span class="grow"></span>
                    <button type="button" class="note-act" title="Edit comment" onclick={() => editComment(c)}>
                      <Icon name="pencil" size={12} />
                    </button>
                    <button type="button" class="note-act danger" title="Remove comment" onclick={() => removeComment(c.id)}>
                      <Icon name="trash-2" size={12} />
                    </button>
                  </div>
                  <p class="note-body">{c.body}</p>
                </div>
              </div>
            {/if}
          {/each}

          {#if showDraftHere && draft}
            <div class="inline-note">
              <form
                class="note-card editing"
                onsubmit={(e) => {
                  e.preventDefault()
                  saveDraft()
                }}
              >
                <div class="note-head">
                  <span class="note-loc mono">{formatCommentLoc(draft)}</span>
                  <span class="muted note-tip">Shift+click another line for a range</span>
                </div>
                <textarea
                  bind:this={draftBox}
                  bind:value={draft.body}
                  class="note-input"
                  rows="2"
                  placeholder="Write review feedback for this line…"
                  onkeydown={(e) => {
                    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                      e.preventDefault()
                      saveDraft()
                    } else if (e.key === 'Escape') {
                      e.preventDefault()
                      draft = null
                    }
                  }}
                ></textarea>
                <div class="note-foot">
                  <button type="button" class="btn compact" onclick={() => (draft = null)}>Cancel</button>
                  <button type="submit" class="btn primary compact" disabled={!draft.body.trim()}>
                    {draft.editingId ? 'Save comment' : 'Add comment'}
                  </button>
                </div>
              </form>
            </div>
          {/if}
        {/each}
      </div>
    {:else if !loading && result && untrackedFiles.length > 0}
      <div class="empty">
        <Icon name="file-text" size={24} />
        <strong>Only untracked files</strong>
        <p class="muted">
          {untrackedFiles.length} untracked file{untrackedFiles.length === 1 ? '' : 's'} present (git diff only shows tracked changes):
        </p>
        <ul class="untracked mono">
          {#each untrackedFiles as f (f.path)}
            <li>
              <span>{f.path}</span>
              {#if f.added > 0}<span class="stat add">+{f.added}</span>{/if}
            </li>
          {/each}
        </ul>
      </div>
    {:else if !loading && !error}
      <div class="empty">
        <Cat mood="thinking" size={56} />
        <strong>{selectedWorktree ? 'No branch differences' : 'Working tree is clean'}</strong>
        <p class="muted">
          {#if selectedPath}
            No differences in <span class="mono">{selectedPath}</span>.
          {:else if selectedWorktree}
            No differences between <span class="mono">{result?.branch || `tofu/${selectedWorktree}`}</span> and <span class="mono">{result?.base || 'main'}</span>.
          {:else}
            There are no uncommitted changes in this checkout.
          {/if}
        </p>
      </div>
    {/if}
  </div>

  {#if scopeComments.length > 0}
    <footer class="review-bar">
      <span class="rev-count">
        <strong>{scopeComments.length}</strong> comment{scopeComments.length === 1 ? '' : 's'}
        {#if hiddenCommentsCount > 0}
          <span class="muted">({hiddenCommentsCount} in other files)</span>
        {/if}
      </span>
      <button type="button" class="btn compact" disabled={sendingReview} onclick={clearComments}>Clear</button>
      <span class="grow"></span>
      {#if onreview && targets.length > 1}
        <select
          class="field target-select"
          aria-label="Send review to"
          value={activeTarget?.id ?? ''}
          disabled={sendingReview}
          onchange={(e) => (pickedTarget = e.currentTarget.value)}
        >
          {#each targets as t (t.id)}
            <option value={t.id}>{t.label}{t.worktree ? ` (${t.worktree})` : ''}</option>
          {/each}
        </select>
      {/if}
      <button type="button" class="btn primary compact" disabled={sendingReview} onclick={sendReview}>
        <Icon name={onreview && activeTarget ? 'send' : copiedReview ? 'check' : 'copy'} size={13} />
        {#if onreview && activeTarget}
          <span>{sendingReview ? 'Sending…' : activeTarget.working ? `Queue for ${activeTarget.label}` : `Send to ${activeTarget.label}`}</span>
        {:else}
          <span>{copiedReview ? 'Copied review' : 'Copy review'}</span>
        {/if}
      </button>
    </footer>
  {/if}
</div>

<style>
  .diff-viewer {
    display: flex;
    flex-direction: column;
    min-height: 0;
    height: 100%;
    background: var(--bg);
    color: var(--fg);
  }
  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px 12px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .scope-group {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    flex-wrap: wrap;
  }
  .scope-select {
    width: auto;
    min-width: 170px;
    max-width: 280px;
    height: 32px;
    padding: 0 10px;
    border-radius: 10px;
    font-size: 13px;
    font-weight: 650;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .branch-meta {
    font-size: 12px;
    white-space: nowrap;
  }
  .actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .btn.compact {
    height: 30px;
    padding: 0 12px;
    font-size: 13px;
  }
  .check-inline {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    font-weight: 650;
    color: var(--fg-soft);
    cursor: pointer;
    padding: 0 4px;
    user-select: none;
  }
  .check-inline input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  .box {
    display: grid;
    place-items: center;
    width: 17px;
    height: 17px;
    border: var(--stroke) solid var(--ink);
    border-radius: 5px;
    color: transparent;
    background: var(--bg-raise);
  }
  .check-inline input:checked + .box {
    background: var(--ink);
    color: var(--bg);
  }
  .check-inline input:focus-visible + .box {
    outline: 2px solid var(--ink);
    outline-offset: 2px;
  }
  .files-strip {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 8px 14px;
    border-bottom: 1px solid var(--line);
    background: var(--bg);
    flex: none;
    overflow-x: auto;
    flex-wrap: nowrap;
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    height: 28px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 650;
    white-space: nowrap;
    transition: background 0.12s, border-color 0.12s, color 0.12s;
  }
  .pill:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .pill.sel {
    border-color: var(--ink);
    background: var(--ink);
    color: var(--bg);
  }
  .pill.sel .stat.add {
    color: #b7efc0;
  }
  .pill.sel .stat.del {
    color: #ffb8b0;
  }
  @media (prefers-color-scheme: dark) {
    :global(:root:not([data-theme='light'])) .pill.sel .stat.add {
      color: #15803d;
    }
    :global(:root:not([data-theme='light'])) .pill.sel .stat.del {
      color: #b91c1c;
    }
  }
  :global(:root[data-theme='dark']) .pill.sel .stat.add {
    color: #15803d;
  }
  :global(:root[data-theme='dark']) .pill.sel .stat.del {
    color: #b91c1c;
  }
  .pill.sel .badge {
    background: color-mix(in srgb, var(--bg) 20%, transparent);
    color: var(--bg);
  }
  .c-pill {
    display: inline-grid;
    place-items: center;
    min-width: 17px;
    height: 17px;
    padding: 0 4px;
    border-radius: 4px;
    background: color-mix(in srgb, var(--amber) 22%, transparent);
    color: var(--amber);
    font-size: 10.5px;
    font-weight: 800;
    font-variant-numeric: tabular-nums;
  }
  .pill.sel .c-pill {
    background: color-mix(in srgb, var(--bg) 24%, transparent);
    color: var(--bg);
  }
  .path-label {
    font-size: 12px;
  }
  .badge {
    display: inline-grid;
    place-items: center;
    width: 16px;
    height: 16px;
    border-radius: 4px;
    font-size: 10.5px;
    font-weight: 800;
    background: var(--bg-hover);
    color: var(--fg-soft);
  }
  .badge.st-added,
  .badge.st-untracked {
    background: color-mix(in srgb, var(--green) 18%, transparent);
    color: var(--green);
  }
  .badge.st-deleted {
    background: color-mix(in srgb, var(--red) 18%, transparent);
    color: var(--red);
  }
  .badge.st-modified {
    background: color-mix(in srgb, var(--amber) 18%, transparent);
    color: var(--amber);
  }
  .badge.st-renamed,
  .badge.st-copied {
    background: color-mix(in srgb, var(--blue) 18%, transparent);
    color: var(--blue);
  }
  .stat {
    font-family: var(--font-mono);
    font-size: 11.5px;
    font-weight: 600;
  }
  .stat.add {
    color: var(--green);
  }
  .stat.del {
    color: var(--red);
  }
  .banner {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 14px;
    font-size: 12.5px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .banner :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .error-banner {
    background: color-mix(in srgb, var(--red) 12%, var(--bg));
    color: var(--red);
  }
  .warn-banner {
    background: color-mix(in srgb, var(--amber) 14%, var(--bg));
    color: var(--fg);
  }
  .warn-banner :global(svg) {
    color: var(--amber);
  }
  .content {
    flex: 1;
    min-height: 0;
  }
  .diff-code {
    padding: 8px 0 18px;
    font-size: 12.5px;
    line-height: 1.55;
    tab-size: 4;
    min-width: max-content;
    transition: opacity 0.12s;
  }
  .diff-code.dimmed {
    opacity: 0.45;
  }
  .diff-line {
    padding: 0 14px;
    white-space: pre;
  }
  .code-row {
    display: flex;
    align-items: stretch;
    padding: 0 14px 0 0;
  }
  .code-row:hover {
    filter: brightness(0.985);
  }
  .code-row.in-range {
    background: color-mix(in srgb, var(--amber) 20%, var(--bg));
  }
  .code-row.has-comment .gutter-btn {
    color: var(--amber);
  }
  .gutter-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: none;
    padding: 0 8px 0 6px;
    margin-right: 8px;
    border: 0;
    border-right: 1px solid var(--line);
    background: color-mix(in srgb, var(--bg-side) 65%, transparent);
    color: var(--muted);
    font-family: var(--font-mono);
    font-size: 11px;
    line-height: 1.55;
    font-variant-numeric: tabular-nums;
    cursor: pointer;
    user-select: none;
  }
  .gutter-btn:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .add-mark {
    display: inline-grid;
    place-items: center;
    width: 14px;
    height: 14px;
    border-radius: 3px;
    opacity: 0;
    color: var(--fg);
    transition: opacity 0.1s;
  }
  .code-row:hover .add-mark,
  .gutter-btn:focus-visible .add-mark {
    opacity: 1;
  }
  @media (hover: none) {
    .add-mark {
      opacity: 0.65;
    }
  }
  .ln {
    min-width: 3ch;
    text-align: right;
  }
  .line-text {
    white-space: pre;
    flex: 1;
  }
  .diff-line.file-start {
    margin-top: 10px;
    padding: 6px 14px;
    font-weight: 700;
    color: var(--fg);
    background: var(--bg-side);
    border-top: 1px solid var(--line);
    border-bottom: 1px solid var(--line);
  }
  .diff-line.file-start:first-child {
    margin-top: 0;
    border-top: 0;
  }
  .diff-line.file-meta {
    color: var(--muted);
    background: color-mix(in srgb, var(--bg-side) 55%, transparent);
    font-weight: 600;
  }
  .diff-line.hunk {
    color: var(--blue);
    background: color-mix(in srgb, var(--blue) 10%, transparent);
    padding-top: 2px;
    padding-bottom: 2px;
    margin-top: 2px;
  }
  .diff-line.add {
    background: color-mix(in srgb, var(--green) 15%, transparent);
    color: color-mix(in srgb, var(--green) 80%, var(--fg));
  }
  .diff-line.del {
    background: color-mix(in srgb, var(--red) 14%, transparent);
    color: color-mix(in srgb, var(--red) 82%, var(--fg));
  }
  .diff-line.ctx {
    color: var(--fg-soft);
  }
  .inline-note {
    position: sticky;
    left: 0;
    width: min(100%, 680px);
    padding: 6px 14px;
    font-family: var(--font-sans);
    white-space: normal;
  }
  .note-card {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 9px 11px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--ink);
    border-radius: 6px;
    background: var(--bg-raise);
  }
  .note-card.editing {
    border-color: var(--ink);
  }
  .note-head {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 11.5px;
  }
  .note-loc {
    font-weight: 700;
    color: var(--fg);
  }
  .note-tip {
    margin-left: auto;
    font-size: 11px;
  }
  .note-body {
    margin: 0;
    font-size: 13px;
    line-height: 1.45;
    color: var(--fg);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .note-act {
    display: inline-grid;
    place-items: center;
    width: 24px;
    height: 24px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--fg-soft);
    cursor: pointer;
  }
  .note-act:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .note-act.danger:hover {
    color: var(--red);
  }
  .note-input {
    width: 100%;
    padding: 7px 9px;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
    color: var(--fg);
    font: inherit;
    font-size: 13px;
    line-height: 1.4;
    resize: vertical;
  }
  .note-input:focus {
    outline: none;
    border-color: var(--ink);
  }
  .note-foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 6px;
  }
  .review-bar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    padding: 8px 14px;
    border-top: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .rev-count {
    font-size: 12.5px;
    font-variant-numeric: tabular-nums;
  }
  .target-select {
    width: auto;
    max-width: 200px;
    height: 30px;
    padding: 0 8px;
    border-radius: 7px;
    font-size: 12.5px;
    font-weight: 600;
  }
  .grow {
    flex: 1;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    gap: 8px;
    padding: 36px 20px;
    min-height: 220px;
  }
  .empty p {
    margin: 0;
    max-width: 420px;
    font-size: 13.5px;
  }
  .untracked {
    margin: 6px 0 0;
    padding: 10px 14px;
    list-style: none;
    border-radius: 10px;
    background: var(--bg-side);
    border: 1px solid var(--line);
    text-align: left;
    font-size: 12.5px;
    max-width: 100%;
  }
  .untracked li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 2px 0;
  }
  @media (max-width: 760px) {
    .toolbar {
      padding: 8px 10px;
    }
    .scope-group,
    .actions {
      width: 100%;
    }
    .scope-select {
      flex: 1;
      min-width: 0;
      max-width: 100%;
    }
    .diff-code {
      font-size: 11.5px;
    }
  }
</style>
