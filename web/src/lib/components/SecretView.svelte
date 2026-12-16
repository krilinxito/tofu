<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import Loading from './Loading.svelte'
  // A secret file: names, with each value shown or changed on its own
  // (DESIGN §12 S6). Values don't stay on screen.
  import { ApiError, type Daemon } from '../api'
  import type { SecretChange, SecretFile, SecretLine } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  let { api, project, path, rev }: { api: Daemon; project: string; path: string; rev: number } = $props()

  const HIDE_AFTER = 30_000

  let f = $state.raw<SecretFile | null>(null)
  let shown = $state<Record<number, string>>({})
  let copied = $state(-1)
  let editing = $state(-1)
  let value = $state('')
  let newKey = $state('')
  let newValue = $state('')
  let busy = $state(false)
  let error = $state('')
  let timers: number[] = []

  function hideAll() {
    shown = {}
    timers.forEach(clearTimeout)
    timers = []
  }
  function stopEditing() {
    editing = -1
    value = ''
  }

  function show(x: SecretFile) {
    // Line numbers only mean something in the version they came with.
    if (f && x.etag !== f.etag) {
      hideAll()
      stopEditing()
    }
    f = x
  }

  async function load() {
    try {
      show(await api.secrets(project, path))
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
  $effect(() => {
    rev
    load()
  })
  $effect(() => {
    const away = () => document.hidden && hideAll()
    document.addEventListener('visibilitychange', away)
    return () => {
      document.removeEventListener('visibilitychange', away)
      timers.forEach(clearTimeout)
    }
  })

  async function act(g: (etag: string) => Promise<void>) {
    if (busy || !f) return
    busy = true
    error = ''
    try {
      await g(f.etag)
    } catch (e) {
      const changed = e instanceof ApiError && e.status === 409
      error = changed ? 'The file had changed on the device. This is the new version: try again.' : e instanceof Error ? e.message : String(e)
      if (changed) await load()
    } finally {
      busy = false
    }
  }

  function reveal(l: SecretLine) {
    if (l.id in shown) {
      delete shown[l.id]
      return
    }
    act(async (etag) => {
      shown[l.id] = await api.revealSecret(project, path, etag, l.id)
      timers.push(window.setTimeout(() => delete shown[l.id], HIDE_AFTER))
    })
  }
  const copy = (l: SecretLine) =>
    act(async (etag) => {
      const v = shown[l.id] ?? (await api.revealSecret(project, path, etag, l.id))
      // As a program reads it: without the quotes around it.
      await navigator.clipboard.writeText(v.replace(/^(["'`])([\s\S]*)\1$/, '$2'))
      copied = l.id
      setTimeout(() => (copied = -1), 1500)
    })
  const change = (c: SecretChange, done?: () => void) =>
    act(async (etag) => {
      show(await api.changeSecret(project, path, etag, c))
      done?.()
    })
  function edit(l: SecretLine) {
    editing = l.id
    value = shown[l.id] ?? ''
  }
  const add = () => change({ key: newKey.trim(), value: newValue }, () => (newKey = newValue = ''))
  const remove = async (l: SecretLine) =>
    (await dialog.confirm({ title: `Remove ${l.key}?`, body: `It is taken out of ${path}.`, ok: 'Remove', danger: true })) &&
    change({ line: l.id, remove: true })
  const focus = (el: HTMLElement) => el.focus()
</script>

<div class="secrets scroll">
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if !f}
    {#if !error}<Loading />{/if}
  {:else if f.binary}
    <div class="note"><Cat mood="grumpy" size={96} /><span>A secret file that can’t be shown as text.</span></div>
  {:else}
    {#each f.lines as l (l.id)}
      {#if l.kind === 'text'}
        {#if l.text?.trim()}<p class="comment">{l.text}</p>{:else}<div class="gap"></div>{/if}
      {:else}
        <div class="row" class:off={l.off}>
          <div class="main">
            {#if l.key}<span class="key">{l.key}{#if l.off}<em>off</em>{/if}</span>{/if}
            {#if editing === l.id}
              <form onsubmit={(e) => (e.preventDefault(), change({ line: l.id, value }, stopEditing))}>
                {#if value.includes('\n')}
                  <textarea class="field" rows="4" bind:value use:focus spellcheck="false" autocapitalize="off"></textarea>
                {:else}
                  <input class="field" bind:value use:focus placeholder="New value" autocomplete="off" spellcheck="false" autocapitalize="off" />
                {/if}
                <button class="btn" type="button" onclick={stopEditing}>Cancel</button>
                <button class="btn primary" disabled={busy}>Save</button>
              </form>
            {:else}
              <span class="val" class:open={l.id in shown}>{l.id in shown ? shown[l.id] : l.empty ? 'empty' : '••••••••'}</span>
            {/if}
          </div>
          {#if editing !== l.id}
            {#if !l.empty}
              <button class="btn icon" title={l.id in shown ? 'Hide' : 'Show for 30 seconds'} onclick={() => reveal(l)}>
                <Icon name={l.id in shown ? 'eye-off' : 'eye'} size={15} />
              </button>
              <button class="btn icon" title="Copy" onclick={() => copy(l)}><Icon name={copied === l.id ? 'check' : 'copy'} size={14} /></button>
            {/if}
            {#if f.editable && l.kind === 'value'}
              <button class="btn icon" title="Change" onclick={() => edit(l)}><Icon name="pencil" size={14} /></button>
              <button class="btn icon danger" title="Remove" onclick={() => remove(l)}><Icon name="trash-2" size={14} /></button>
            {/if}
          {/if}
        </div>
      {/if}
    {:else}
      <p class="note">Empty file</p>
    {/each}
    {#if f.editable}
      <form class="add" onsubmit={(e) => (e.preventDefault(), add())}>
        <input class="field" placeholder="NAME" bind:value={newKey} autocomplete="off" spellcheck="false" autocapitalize="characters" />
        <input class="field" placeholder="Value" bind:value={newValue} autocomplete="off" spellcheck="false" autocapitalize="off" />
        <button class="btn primary" disabled={busy || !newKey.trim()}>Add</button>
      </form>
    {/if}
  {/if}
</div>

<style>
  .secrets {
    height: 100%;
    padding: 10px 14px 30px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 7px 0;
    border-bottom: 1px solid var(--line);
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .key {
    font: 600 12.5px/1.5 var(--font-mono);
    overflow-wrap: anywhere;
  }
  .off .key {
    color: var(--muted);
  }
  .key em {
    margin-left: 6px;
    font: 500 11.5px var(--font-ui);
    color: var(--muted);
  }
  .val {
    font: 12.5px/1.5 var(--font-mono);
    color: var(--muted);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .val.open {
    color: var(--fg-soft);
  }
  .comment {
    margin: 10px 0 2px;
    font: 12px/1.5 var(--font-mono);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .gap {
    height: 10px;
  }
  form {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  form .field {
    flex: 1 1 100px;
    width: auto;
    min-width: 0;
    height: 34px;
    font: 12.5px var(--font-mono);
  }
  textarea.field {
    height: auto;
    flex-basis: 100%;
    padding: 8px 14px;
  }
  .add {
    padding-top: 16px;
  }
  .note {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    margin: 40px auto;
    font-size: 13px;
    color: var(--muted);
  }
  .error {
    margin: 0 0 8px;
    font-size: 13px;
    color: var(--red);
  }
</style>
