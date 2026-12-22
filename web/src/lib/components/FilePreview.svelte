<script lang="ts">
  import Loading from './Loading.svelte'
  import { tick } from 'svelte'
  import type { Daemon } from '../api'
  import { humanSize, previewKind } from '../preview'
  import type { Entry } from '../types'
  import AudioView from './AudioView.svelte'
  import Cat from './Cat.svelte'
  import PdfView from './PdfView.svelte'
  import SecretView from './SecretView.svelte'
  import TextView from './TextView.svelte'

  // `rev` goes up each time the file changes on the device.
  let { api, project, entry, rev, onopen }: {
    api: Daemon
    project: string
    entry: Entry
    rev: number
    onopen: (path: string) => void
  } = $props()

  const path = $derived(entry.path)
  const kind = $derived(entry.secret ? 'secret' : previewKind(entry.name, entry.size))
  let failed = $state('')
  let url = $state('')
  let full = $state(false) // an image at its real size

  const fail = (why: string) => (failed = why)

  /** Between the whole image and its real size, around the touched point. */
  async function zoom(e: MouseEvent) {
    const box = (e.currentTarget as HTMLElement).parentElement!
    const img = box.querySelector('img')!.getBoundingClientRect()
    const [x, y] = [(e.clientX - img.x) / img.width, (e.clientY - img.y) / img.height]
    full = !full
    await tick()
    if (full && e.detail) box.scrollTo(x * box.scrollWidth - box.clientWidth / 2, y * box.scrollHeight - box.clientHeight / 2)
  }

  $effect(() => {
    rev
    const [p, k] = [path, kind]
    failed = ''
    if (k !== 'image' && k !== 'video') return
    let live = true
    let made = ''
    const get = k === 'video' ? api.fileLink(project, p) : api.file(project, p).then(async (r) => (made = URL.createObjectURL(await r.blob())))
    get
      .then((u) => {
        if (live) url = u
        else if (made) URL.revokeObjectURL(made)
      })
      .catch((e) => live && fail(e instanceof Error ? e.message : String(e)))
    return () => {
      live = false
      // The old picture stays until the new one is here.
      const old = made
      if (old) setTimeout(() => URL.revokeObjectURL(old), 10_000)
    }
  })
</script>

{#if failed}
  <div class="center"><Cat mood="surprised" size={96} /><span>{failed}</span></div>
{:else if kind === 'secret'}
  <SecretView {api} {project} {path} {rev} />
{:else if kind === 'text'}
  <TextView {api} {project} {entry} {rev} {onopen} />
{:else if kind === 'large'}
  <div class="center"><Cat mood="reading" size={96} /><span>Too large to show here ({humanSize(entry.size)}). You can download it.</span></div>
{:else if kind === 'pdf'}
  {#key rev}<PdfView {api} {project} {path} size={entry.size} onfail={fail} />{/key}
{:else if kind === 'audio'}
  {#key rev}<AudioView {api} {project} {path} size={entry.size} onfail={fail} />{/key}
{:else if !url}
  <div class="center"><Loading /></div>
{:else if kind === 'image'}
  <div class="image" class:full>
    <button title={full ? 'Fit to the screen' : 'Real size'} onclick={zoom}>
      <img src={url} alt={entry.name} onerror={() => fail('This image can’t be shown.')} />
    </button>
  </div>
{:else if kind === 'video'}
  <!-- svelte-ignore a11y_media_has_caption -->
  <div class="video"><video src={url} controls playsinline onerror={() => fail('This browser can’t play it. You can download it.')}></video></div>
{/if}

<style>
  .center {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    height: 100%;
    padding: 20px;
    text-align: center;
    font-size: 13px;
    color: var(--muted);
  }
  .image {
    height: 100%;
    overflow: auto;
  }
  .image button,
  .video {
    display: grid;
    place-items: center;
    grid-template: minmax(0, 1fr) / minmax(0, 1fr);
    width: 100%;
    height: 100%;
    padding: 14px;
  }
  .image button {
    border: 0;
    border-radius: 0;
    background: none;
    cursor: zoom-in;
  }
  img,
  video {
    max-width: 100%;
    max-height: 100%;
  }
  img {
    background: repeating-conic-gradient(var(--bg-hover) 0 25%, transparent 0 50%) 0 0 / 16px 16px;
  }
  .image.full button {
    grid-template: auto / auto;
    width: max-content;
    height: max-content;
    min-width: 100%;
    min-height: 100%;
    cursor: zoom-out;
  }
  .image.full img {
    max-width: none;
    max-height: none;
  }
</style>
