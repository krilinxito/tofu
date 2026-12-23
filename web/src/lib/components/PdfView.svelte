<script lang="ts">
  import Loading from './Loading.svelte'
  // pdf.js, because browsers on phones can't show a PDF inside a page.
  import { tick } from 'svelte'
  import type { PDFDocumentLoadingTask, PDFDocumentProxy } from 'pdfjs-dist'
  import worker from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url'
  import type { Daemon } from '../api'
  import { MAX_LOAD } from '../preview'
  import Icon from './Icon.svelte'

  // One per version of a file: the parent remounts it when it changes.
  let { api, project, path, size, onfail }: {
    api: Daemon
    project: string
    path: string
    size: number
    onfail: (why: string) => void
  } = $props()

  const ZOOMS = [1, 1.5, 2, 3]
  const MAX_PIXELS = 12e6 // per page: phones refuse bigger canvases

  let doc = $state.raw<PDFDocumentProxy | null>(null)
  let count = $state(0)
  let shape = $state(0.7) // width / height, until a page is drawn
  let width = $state(0)
  let zoom = $state(0)
  let current = $state(1)
  let box = $state<HTMLElement>()

  $effect(() => {
    let live = true
    let task: PDFDocumentLoadingTask | undefined
    ;(async () => {
      const pdfjs = await import('pdfjs-dist/legacy/build/pdf.mjs')
      pdfjs.GlobalWorkerOptions.workerSrc = worker
      // Big ones are read in pieces, as their pages are shown.
      const from =
        size <= MAX_LOAD
          ? { data: new Uint8Array(await (await api.file(project, path)).arrayBuffer()) }
          : {
              url: api.apiURL(`/projects/${encodeURIComponent(project)}/file?${new URLSearchParams({ path })}`),
              httpHeaders: { Authorization: `Bearer ${api.dev.token}` },
              disableStream: true,
              disableAutoFetch: true,
            }
      if (!live) return
      const parts = `${location.origin}/pdf/`
      task = pdfjs.getDocument({
        ...from,
        cMapUrl: parts + 'cmaps/',
        cMapPacked: true,
        standardFontDataUrl: parts + 'standard_fonts/',
        wasmUrl: parts + 'wasm/',
        iccUrl: parts + 'iccs/',
      })
      const d = await task.promise
      const first = (await d.getPage(1)).getViewport({ scale: 1 })
      if (!live) return
      shape = first.width / first.height
      count = d.numPages
      doc = d
    })().catch((e) => {
      if (live) onfail(e?.name === 'PasswordException' ? 'This PDF has a password.' : `Can’t show this PDF: ${e?.message ?? e}`)
    })
    return () => {
      live = false
      task?.destroy()
    }
  })

  /** Draws a page while it's near the screen, and frees it when it isn't. */
  function page(el: HTMLElement, p: { n: number; w: number }) {
    const n = p.n
    let w = p.w
    let near = false
    let turn = 0
    let cancel = () => {}

    function stop() {
      turn++
      cancel()
    }
    async function draw() {
      stop()
      const mine = turn
      if (!near || !doc || !w) return
      try {
        const pg = await doc.getPage(n)
        if (mine !== turn) return
        const one = pg.getViewport({ scale: 1 })
        el.style.aspectRatio = String(one.width / one.height)
        const ratio = Math.min(devicePixelRatio || 1, 2, Math.sqrt(MAX_PIXELS / ((w * w * one.height) / one.width)))
        const viewport = pg.getViewport({ scale: (w / one.width) * ratio })
        const canvas = document.createElement('canvas')
        canvas.width = Math.floor(viewport.width)
        canvas.height = Math.floor(viewport.height)
        const job = pg.render({ canvas, viewport })
        cancel = () => job.cancel()
        await job.promise
        if (mine === turn) el.replaceChildren(canvas)
      } catch {
        /* cancelled: scrolled away, resized or closed */
      }
    }

    const nearby = new IntersectionObserver(
      ([e]) => {
        near = e.isIntersecting
        if (near) draw()
        else {
          stop()
          el.replaceChildren()
        }
      },
      { root: box, rootMargin: '600px 0px' },
    )
    const middle = new IntersectionObserver(([e]) => e.isIntersecting && (current = n), { root: box, rootMargin: '-50% 0px -50% 0px' })
    nearby.observe(el)
    middle.observe(el)
    return {
      update(p: { n: number; w: number }) {
        if (p.w === w) return
        w = p.w
        draw()
      },
      destroy() {
        stop()
        nearby.disconnect()
        middle.disconnect()
      },
    }
  }

  const w = $derived(Math.floor(Math.min(Math.max(width - 24, 0), 900) * ZOOMS[zoom]))

  // Zooming and turning the phone keep the middle of the screen in place.
  $effect.pre(() => {
    w
    if (!box) return
    const el = box
    const x = (el.scrollLeft + el.clientWidth / 2) / el.scrollWidth
    const y = (el.scrollTop + el.clientHeight / 2) / el.scrollHeight
    tick().then(() => el.scrollTo(x * el.scrollWidth - el.clientWidth / 2, y * el.scrollHeight - el.clientHeight / 2))
  })
</script>

<div class="pdf">
  <div class="pages scroll" bind:this={box} bind:clientWidth={width}>
    {#if doc && box}
      {#each { length: count }, i}
        <div class="page" style:width="{w}px" style:aspect-ratio={shape} use:page={{ n: i + 1, w }}></div>
      {/each}
    {:else}
      <div class="note"><Loading /></div>
    {/if}
  </div>
  {#if doc}
    <div class="bar">
      <button class="btn icon" title="Smaller" disabled={!zoom} onclick={() => zoom--}><Icon name="minus" size={15} /></button>
      <span>{current} / {count}</span>
      <button class="btn icon" title="Larger" disabled={zoom === ZOOMS.length - 1} onclick={() => zoom++}><Icon name="plus" size={15} /></button>
    </div>
  {/if}
</div>

<style>
  .pdf {
    position: relative;
    height: 100%;
    background: var(--bg-side);
  }
  .pages {
    height: 100%;
    padding: 12px;
    overflow: auto;
  }
  .page {
    margin: 0 auto 12px;
    background: #fff;
    box-shadow: 0 1px 4px #0002;
  }
  .page :global(canvas) {
    display: block;
    width: 100%;
    height: 100%;
  }
  .bar {
    position: absolute;
    bottom: calc(14px + env(safe-area-inset-bottom));
    left: 50%;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 2px 4px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--ink);
    border-radius: 6px;
    background: var(--bg-raise);
    box-shadow: var(--shadow);
    font-size: 12.5px;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    transform: translateX(-50%);
  }
  .btn:disabled {
    opacity: 0.3;
    cursor: default;
  }
  .note {
    display: flex;
    justify-content: center;
    margin-top: 30vh;
    font-size: 13px;
    color: var(--muted);
  }
</style>
