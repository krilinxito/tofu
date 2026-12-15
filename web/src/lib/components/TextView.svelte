<script lang="ts">
  import Loading from './Loading.svelte'
  // A text file: read, and after "Edit" changed. A save only goes through if
  // the file is still the version that was opened (DESIGN §16).
  import { onDestroy } from 'svelte'
  import { ApiError, type Daemon } from '../api'
  import type { Editor } from '../editor'
  import { humanSize, isMarkdown, looksBinary } from '../preview'
  import { decodeText, draft, type TextFile } from '../text'
  import type { Entry } from '../types'
  import Icon from './Icon.svelte'
  import MarkdownFile from './MarkdownFile.svelte'

  // One per file: the parent remounts it for another path.
  let { api, project, entry, rev, onopen }: {
    api: Daemon
    project: string
    entry: Entry
    rev: number
    onopen: (path: string) => void
  } = $props()

  type Version = TextFile & { etag: string }

  let host: HTMLElement
  let ed: Editor | null = null
  let base = $state.raw<Version | null>(null) // what's on the device, as far as we know
  let theirs = $state.raw<Version | null>(null) // a newer version, while there are changes here
  let text = $state('')
  let editing = $state(false)
  let dirty = $state(false)
  let saving = $state(false)
  let source = $state(false)
  let note = $state('')
  let error = $state('')
  let gone = false
  let timer = 0

  const path = $derived(entry.path)
  const md = $derived(isMarkdown(entry.name))
  const rendered = $derived(md && !source && !editing)
  const locked = $derived(base?.readonly || (/(^|\/)\.git\//i.test(path) ? 'Git’s own files can only be read.' : ''))
  const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

  async function read(): Promise<Version | null> {
    const res = await api.file(project, path)
    const b = new Uint8Array(await res.arrayBuffer())
    if (looksBinary(b)) return null
    return { ...decodeText(b), etag: res.headers.get('ETag') ?? '' }
  }

  // Runs when the file opens and each time it changes on the device.
  $effect(() => {
    rev
    sync()
  })
  async function sync() {
    let v: Version | null
    try {
      v = await read()
    } catch (e) {
      if (gone) return
      if (base) error = e instanceof ApiError && e.status === 404 ? 'This file was deleted on the device.' : message(e)
      else note = message(e)
      return
    }
    if (gone) return
    error = ''
    if (!v) {
      note = `Binary file (${humanSize(entry.size)})`
      return
    }
    if (!base) {
      const d = v.readonly ? undefined : draft.get(api.dev.url, project, path)
      text = d?.text ?? v.text
      base = d ? { ...v, etag: d.etag } : v
      if (d) {
        editing = dirty = true
        if (d.etag !== v.etag) theirs = v
      }
    } else if (v.etag === base.etag) theirs = null
    else if (dirty) theirs = v
    else take(v)
  }

  /** Shows a version from the device, dropping what was typed here. */
  function take(v: Version) {
    clearTimeout(timer)
    base = v
    theirs = null
    text = v.text
    dirty = false
    draft.drop(api.dev.url, project, path)
    ed?.replace(v.text, v.eol, editing && !v.readonly)
  }

  $effect(() => {
    if (!base || rendered || ed) return
    const eol = base.eol
    import('../editor').then(
      ({ createEditor }) => {
        if (gone || ed) return
        ed = createEditor(host, {
          name: entry.name,
          text,
          eol,
          editable: editing,
          onchange: () => {
            dirty = true
            clearTimeout(timer)
            timer = window.setTimeout(keep, 300)
          },
          onsave: save,
        })
      },
      () => (error = 'Can’t load the editor. Reload the page.'),
    )
  })

  /** Keeps what was typed, in case the user leaves without saving. */
  function keep() {
    clearTimeout(timer)
    if (!ed || !base) return
    text = ed.text()
    dirty = text !== base.text
    if (dirty) draft.set(api.dev.url, project, path, { text, etag: base.etag })
    else draft.drop(api.dev.url, project, path)
  }
  onDestroy(() => {
    if (editing) keep()
    gone = true
    ed?.destroy()
  })

  function edit() {
    editing = true
    ed?.setEditable(true)
  }
  function discard() {
    editing = false
    error = ''
    if (base) take(theirs ?? base)
  }
  function keepMine() {
    base = theirs
    theirs = null
    keep()
  }

  async function save() {
    keep()
    if (saving || !base || theirs) return
    if (!dirty) return stopEditing()
    saving = true
    error = ''
    const sent = text
    try {
      const etag = await api.writeFile(project, path, base.etag, sent)
      base = { ...base, text: sent, etag }
      if (gone) return draft.drop(api.dev.url, project, path)
      keep() // more may have been typed meanwhile
      if (!dirty) stopEditing()
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) await sync()
      else error = `Not saved: ${message(e)}`
    } finally {
      saving = false
    }
  }
  function stopEditing() {
    editing = false
    ed?.setEditable(false)
  }
</script>

<div class="text">
  {#if base && !note}
    <div class="tools">
      {#if md && !editing}
        <div class="two">
          <button class:sel={!source} onclick={() => (source = false)}>Page</button>
          <button class:sel={source} onclick={() => (source = true)}>Source</button>
        </div>
      {/if}
      <span class="state">{locked || (saving ? 'Saving…' : editing && dirty ? 'Not saved' : '')}</span>
      {#if editing}
        <button class="btn" onclick={discard}>{dirty ? 'Discard' : 'Cancel'}</button>
        <button class="btn primary" disabled={saving || !!theirs || !dirty} onclick={save}>Save</button>
      {:else if !locked}
        <button class="btn" onclick={edit}><Icon name="pencil" size={14} />Edit</button>
      {/if}
    </div>
  {/if}
  {#if theirs}
    <div class="conflict" role="alert">
      <span>This file changed on the device while you were editing.</span>
      <div>
        <button class="btn outline" onclick={keepMine}>Keep mine</button>
        <button class="btn outline" onclick={() => take(theirs!)}>Use theirs</button>
      </div>
    </div>
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if note}
    <p class="note"><Icon name="file" size={18} />{note}</p>
  {:else if !base}
    <Loading />
  {/if}
  <div class="body" hidden={!base || !!note}>
    {#if rendered && base}<MarkdownFile {api} {project} {path} {text} {onopen} />{/if}
    <div class="editor" hidden={rendered} bind:this={host}></div>
  </div>
</div>

<style>
  .text {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: none;
    min-height: 40px;
    padding: 4px 8px 4px 12px;
    font-size: 13px;
  }
  .tools .btn {
    height: 30px;
  }
  .state {
    flex: 1;
    min-width: 0;
    color: var(--muted);
  }
  .two button {
    padding: 4px 8px;
    border: 0;
    background: none;
    color: var(--muted);
    font-weight: 600;
  }
  .two button.sel {
    color: var(--fg);
  }
  .conflict {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    background: var(--bg-side);
    font-size: 13px;
  }
  .conflict span {
    flex: 1 1 200px;
  }
  .conflict div {
    display: flex;
    gap: 6px;
  }
  .error {
    margin: 0;
    padding: 8px 12px;
    font-size: 13px;
    color: var(--red);
  }
  .note {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    margin: auto;
    font-size: 13px;
    color: var(--muted);
  }
  .body {
    flex: 1;
    min-height: 0;
  }
  .editor {
    height: 100%;
  }
  [hidden] {
    display: none;
  }
</style>
