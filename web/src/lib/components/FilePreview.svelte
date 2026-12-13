<script lang="ts">
  import type { Daemon } from '../api'
  import { humanSize, looksBinary, previewKind } from '../preview'
  import type { Entry } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  let { api, project, entry }: { api: Daemon; project: string; entry: Entry } = $props()

  const kind = $derived(previewKind(entry.name, entry.size))
  let url = $state('')
  let lines = $state<string[] | null>(null)
  let note = $state('')
  let failed = $state(false)
  let loading = $state(true)

  $effect(() => {
    const e = entry
    const k = kind
    let cancelled = false
    let made = ''
    url = ''
    lines = null
    note = ''
    failed = false
    loading = true
    if (e.secret) {
      note = 'Secret file: not shown'
      loading = false
      return
    }
    if (k === 'large') {
      note = `Too large to preview (${humanSize(e.size)})`
      loading = false
      return
    }
    api
      .file(project, e.path)
      .then(async (res) => {
        const blob = await res.blob()
        if (cancelled) return
        if (k === 'text') {
          const bytes = new Uint8Array(await blob.arrayBuffer())
          if (looksBinary(bytes)) note = `Binary file (${humanSize(e.size)})`
          else lines = new TextDecoder().decode(bytes).replace(/\r\n/g, '\n').split('\n')
        } else {
          made = URL.createObjectURL(blob)
          url = made
        }
      })
      .catch((err) => {
        if (cancelled) return
        failed = true
        note = err instanceof Error ? err.message : String(err)
      })
      .finally(() => !cancelled && (loading = false))
    return () => {
      cancelled = true
      if (made) URL.revokeObjectURL(made)
    }
  })
</script>

<div class="preview">
  {#if loading}
    <p class="center muted">Loading…</p>
  {:else if note}
    <div class="center muted">
      {#if entry.secret}
        <Cat mood="grumpy" size={96} />
      {:else if failed}
        <Cat mood="surprised" size={96} />
      {:else}
        <Icon name="file" size={18} />
      {/if}
      <span>{note}</span>
    </div>
  {:else if lines}
    <pre class="code scroll">{#each lines as l, i (i)}<span class="ln">{i + 1}</span>{l}{'\n'}{/each}</pre>
  {:else if kind === 'image'}
    <div class="media scroll"><img src={url} alt={entry.name} /></div>
  {:else if kind === 'pdf'}
    <iframe src={url} title={entry.name}></iframe>
    <a class="open muted" href={url} target="_blank" rel="noopener">Open in a new tab</a>
  {:else if kind === 'audio'}
    <div class="media"><audio src={url} controls></audio></div>
  {:else if kind === 'video'}
    <div class="media"><!-- svelte-ignore a11y_media_has_caption --><video src={url} controls></video></div>
  {/if}
</div>

<style>
  .preview {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .center {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    margin: auto;
    font-size: 13px;
  }
  .code {
    flex: 1;
    margin: 0;
    padding: 10px 14px 24px 0;
    font: 12.5px/1.55 var(--font-mono);
    tab-size: 4;
    white-space: pre;
  }
  .ln {
    display: inline-block;
    width: 4.5em;
    padding-right: 1.2em;
    text-align: right;
    color: var(--muted);
    opacity: 0.6;
    user-select: none;
  }
  .media {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 16px;
  }
  .media img,
  .media video {
    max-width: 100%;
    max-height: 100%;
  }
  .media img {
    background: repeating-conic-gradient(var(--bg-hover) 0 25%, transparent 0 50%) 0 0 / 16px 16px;
  }
  iframe {
    flex: 1;
    border: 0;
    width: 100%;
  }
  .open {
    padding: 6px 12px;
    font-size: 12px;
  }
</style>
