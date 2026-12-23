<script lang="ts">
  import { untrack } from 'svelte'
  import type { Daemon } from '../api'
  import type { PreviewSession, PreviewTargets } from '../types'
  import {
    formatDesignBrief,
    hasMeaningfulChange,
    parseTargetInput,
    shortSourceLabel,
    type DesignChangeItem,
    type ElementSnapshot,
  } from '../designDiff'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  let {
    api,
    project,
    agentName = 'Agent',
    canSend = false,
    expanded = false,
    onexpand,
    onapply,
    onclose,
  }: {
    api: Daemon
    project: string
    agentName?: string
    canSend?: boolean
    expanded?: boolean
    onexpand?: () => void
    onapply: (brief: string) => boolean | void | Promise<boolean | void>
    onclose: () => void
  } = $props()

  type CanvasMode = 'select' | 'annotate' | 'interact'
  type ViewportKey = 'fill' | 'desktop' | 'tablet' | 'phone'
  type InspectorTab = 'style' | 'layout'

  const VIEWPORTS: Record<ViewportKey, { label: string; width: number | null }> = {
    fill: { label: 'Fill', width: null },
    desktop: { label: '1280', width: 1280 },
    tablet: { label: '768', width: 768 },
    phone: { label: '390', width: 390 },
  }

  const STORAGE_KEY = $derived(`tofu.canvas.target.${project}`)

  let targets = $state<PreviewTargets>({ ports: [], files: [] })
  let scanning = $state(false)
  let targetInput = $state('')
  let targetLabel = $state('')
  let session = $state<(PreviewSession & { fullUrl: string }) | null>(null)
  let loading = $state(false)
  let error = $state('')
  let framework = $state('')
  let pageTitle = $state('')
  let reloadNonce = $state(0)

  let mode = $state<CanvasMode>('select')
  let viewport = $state<ViewportKey>('fill')
  let inspectorTab = $state<InspectorTab>('style')
  let showLauncher = $state(false)

  let selected = $state<ElementSnapshot | null>(null)
  let changes = $state<Record<string, DesignChangeItem>>({})
  let order = $state<string[]>([])
  let copied = $state(false)

  let iframeEl = $state<HTMLIFrameElement | null>(null)
  let stageEl = $state<HTMLDivElement | null>(null)
  let rootEl = $state<HTMLDivElement | null>(null)
  let noteInputEl = $state<HTMLInputElement | null>(null)

  let stageSize = $state({ w: 600, h: 480 })
  let rootWidth = $state(600)

  const sideInspector = $derived(rootWidth >= 900)
  const activeChanges = $derived(
    order
      .map((sel) => changes[sel])
      .filter((item): item is DesignChangeItem => !!item && hasMeaningfulChange(item)),
  )
  const selectedChange = $derived(selected ? changes[selected.selector] ?? null : null)

  // Responsive Figma-like zoom-to-fit for fixed viewport presets.
  const presetWidth = $derived(VIEWPORTS[viewport].width)
  const scale = $derived.by(() => {
    if (!presetWidth) return 1
    const avail = Math.max(240, stageSize.w - 28)
    return avail >= presetWidth ? 1 : Math.max(0.28, Math.round((avail / presetWidth) * 100) / 100)
  })
  const frameHeight = $derived.by(() => {
    const avail = Math.max(260, stageSize.h - 24)
    return presetWidth ? Math.round(avail / scale) : avail
  })

  function sendToFrame(type: string, data: Record<string, unknown> = {}) {
    if (!iframeEl?.contentWindow || !session) return
    iframeEl.contentWindow.postMessage({ __tofu: true, nonce: session.nonce, type, ...data }, '*')
  }

  function syncPins() {
    const pins = activeChanges.map((item, idx) => ({
      selector: item.selector,
      index: idx + 1,
      label: item.note.trim() || item.label,
      kind: item.note.trim() ? 'note' : 'edit',
    }))
    sendToFrame('tofu:setPins', { pins })
  }

  // Observe stage & container sizes for responsive Figma zoom & side-vs-bottom inspector layout.
  $effect(() => {
    const ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.target === stageEl) {
          stageSize = { w: entry.contentRect.width, h: entry.contentRect.height }
        } else if (entry.target === rootEl) {
          rootWidth = entry.contentRect.width
        }
      }
    })
    if (stageEl) ro.observe(stageEl)
    if (rootEl) ro.observe(rootEl)
    return () => ro.disconnect()
  })

  // Listen for authenticated postMessage events from the sandboxed preview iframe.
  $effect(() => {
    const onMessage = (e: MessageEvent) => {
      const d = e.data
      if (!d || !d.__tofu || !session || d.nonce !== session.nonce) return
      if (iframeEl?.contentWindow && e.source !== iframeEl.contentWindow) return

      switch (d.type) {
        case 'tofu:ready':
          loading = false
          framework = d.framework || ''
          pageTitle = d.title || ''
          sendToFrame('tofu:mode', { mode })
          syncPins()
          break
        case 'tofu:selected':
          if (d.element) {
            selected = d.element as ElementSnapshot
            if (d.annotate) {
              ensureChange(selected)
              requestAnimationFrame(() => noteInputEl?.focus())
            }
          }
          break
        case 'tofu:textChanged':
          if (d.element && typeof d.selector === 'string') {
            selected = d.element as ElementSnapshot
            const entry = ensureChange(selected)
            if (d.from === d.to) {
              delete entry.text
            } else {
              entry.text = { from: String(d.from ?? ''), to: String(d.to ?? '') }
            }
            changes = { ...changes, [entry.selector]: { ...entry } }
            syncPins()
          }
          break
        case 'tofu:pinClick':
          if (typeof d.selector === 'string') {
            requestAnimationFrame(() => noteInputEl?.focus())
          }
          break
      }
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  })

  // Sync mode whenever toggled.
  $effect(() => {
    void mode
    sendToFrame('tofu:mode', { mode })
  })

  // Discover active local ports and static project HTML entries on mount / project change.
  $effect(() => {
    const p = project
    void p
    untrack(() => {
      scanTargets()
      const saved = localStorage.getItem(STORAGE_KEY)
      if (saved && !session) {
        targetInput = saved
      }
    })
  })

  async function scanTargets() {
    scanning = true
    try {
      targets = await api.previewTargets(project)
    } catch {
      targets = { ports: [], files: [] }
    } finally {
      scanning = false
    }
  }

  async function openTarget(raw: string) {
    const parsed = parseTargetInput(raw)
    if (!parsed) {
      error = 'Enter a local port (e.g. 5173, localhost:3000) or a project .html file (e.g. site/index.html).'
      return
    }
    error = ''
    loading = true
    showLauncher = false
    selected = null
    changes = {}
    order = []
    framework = ''
    pageTitle = ''
    try {
      const created =
        parsed.mode === 'port'
          ? await api.createPreviewSession({ mode: 'port', port: parsed.port, path: parsed.path })
          : await api.createPreviewSession({ mode: 'project', project, entry: parsed.entry })
      session = created
      targetInput = parsed.display
      targetLabel = parsed.display
      reloadNonce += 1
      localStorage.setItem(STORAGE_KEY, parsed.display)
    } catch (e) {
      loading = false
      error = e instanceof Error ? e.message : String(e)
    }
  }

  function reloadFrame() {
    if (!session) {
      if (targetInput.trim()) openTarget(targetInput)
      else scanTargets()
      return
    }
    openTarget(targetInput || targetLabel)
  }

  function ensureChange(el: ElementSnapshot): DesignChangeItem {
    const existing = changes[el.selector]
    if (existing) return existing
    const created: DesignChangeItem = {
      selector: el.selector,
      label: el.label,
      tag: el.tag,
      source: el.source,
      styles: {},
      note: '',
    }
    changes = { ...changes, [el.selector]: created }
    if (!order.includes(el.selector)) order = [...order, el.selector]
    return created
  }

  function baselineValue(el: ElementSnapshot, prop: string): string {
    const c = el.computed as unknown as Record<string, string | number>
    if (prop === 'backgroundColor' && el.computed.backgroundAlpha === 0) return 'transparent'
    return String(c[prop] ?? '')
  }

  function setStyle(prop: string, value: string) {
    if (!selected) return
    const sel = selected.selector
    const entry = ensureChange(selected)
    const prev = entry.styles[prop]
    const from = prev ? prev.from : baselineValue(selected, prop)
    const nextStyles = { ...entry.styles }
    if (value === from) {
      delete nextStyles[prop]
      sendToFrame('tofu:reset', { selector: sel, prop })
    } else {
      nextStyles[prop] = { from, to: value }
      sendToFrame('tofu:patch', { selector: sel, styles: { [prop]: value } })
    }
    changes = { ...changes, [sel]: { ...entry, styles: nextStyles } }
    syncPins()
  }

  function resetStyle(prop: string) {
    if (!selected) return
    const sel = selected.selector
    const entry = changes[sel]
    if (!entry) return
    const nextStyles = { ...entry.styles }
    delete nextStyles[prop]
    changes = { ...changes, [sel]: { ...entry, styles: nextStyles } }
    sendToFrame('tofu:reset', { selector: sel, prop })
    syncPins()
  }

  function setText(next: string) {
    if (!selected) return
    const sel = selected.selector
    const entry = ensureChange(selected)
    const from = entry.text ? entry.text.from : (selected.origText ?? selected.text)
    const updated: DesignChangeItem = { ...entry }
    if (next === from) {
      delete updated.text
      sendToFrame('tofu:reset', { selector: sel, prop: '__text__' })
    } else {
      updated.text = { from, to: next }
      sendToFrame('tofu:patch', { selector: sel, text: next })
    }
    changes = { ...changes, [sel]: updated }
    syncPins()
  }

  function setNote(text: string) {
    if (!selected) return
    const sel = selected.selector
    const entry = ensureChange(selected)
    changes = { ...changes, [sel]: { ...entry, note: text } }
    syncPins()
  }

  function revertItem(selector: string) {
    const next = { ...changes }
    delete next[selector]
    changes = next
    order = order.filter((s) => s !== selector)
    sendToFrame('tofu:reset', { selector })
    syncPins()
  }

  function revertAll() {
    changes = {}
    order = []
    sendToFrame('tofu:resetAll')
    sendToFrame('tofu:setPins', { pins: [] })
  }

  function pxVal(v: string | undefined): number {
    const n = parseFloat(v ?? '0')
    return Number.isFinite(n) ? Math.round(n) : 0
  }

  function currentProp(prop: string): string {
    if (!selected) return ''
    const patched = selectedChange?.styles[prop]?.to
    if (patched !== undefined) return patched
    return baselineValue(selected, prop)
  }

  function isModified(prop: string): boolean {
    const d = selectedChange?.styles[prop]
    return !!(d && d.from !== d.to)
  }

  function applyShadowPreset(kind: 'none' | 'soft' | 'card') {
    const val =
      kind === 'none'
        ? 'none'
        : kind === 'soft'
          ? '0 4px 14px rgba(24, 28, 36, 0.08)'
          : '0 10px 28px rgba(24, 28, 36, 0.14)'
    setStyle('boxShadow', val)
  }

  async function copyBrief() {
    const brief = formatDesignBrief(targetLabel || 'preview', activeChanges, framework)
    if (!brief) return
    try {
      await navigator.clipboard.writeText(brief)
      copied = true
      setTimeout(() => (copied = false), 1800)
    } catch {
      /* clipboard unavailable */
    }
  }

  let sending = $state(false)

  async function sendBrief() {
    if (sending) return
    const brief = formatDesignBrief(targetLabel || 'preview', activeChanges, framework)
    if (!brief) return
    sending = true
    try {
      const ok = await onapply(brief)
      if (ok === false) return
      changes = {}
      order = []
      sendToFrame('tofu:setPins', { pins: [] })
    } finally {
      sending = false
    }
  }
</script>

<div class="canvas-pane" bind:this={rootEl}>
  <header class="bar">
    <form
      class="url-form"
      onsubmit={(e) => {
        e.preventDefault()
        openTarget(targetInput)
      }}
    >
      <span class="stamp" title="Tofu Design Canvas">
        <Icon name="layout-template" size={13} />
      </span>
      <input
        class="url-input mono"
        bind:value={targetInput}
        placeholder="localhost:5173 or site/index.html"
        aria-label="Preview port or HTML file"
      />
      <button class="btn icon tiny" type="submit" title="Load target">
        <Icon name="arrow-up" size={13} />
      </button>
    </form>

    <button class="btn icon tiny" title="Refresh preview" onclick={reloadFrame}>
      <Icon name="refresh-cw" size={13} />
    </button>
    {#if session}
      <button
        class="btn icon tiny"
        class:on={showLauncher}
        title="Switch target (detected ports & HTML files)"
        onclick={() => {
          showLauncher = !showLauncher
          if (showLauncher) scanTargets()
        }}
      >
        <Icon name="globe" size={13} />
      </button>
    {/if}
    {#if onexpand}
      <button class="btn icon tiny" title={expanded ? 'Restore split width' : 'Expand canvas'} onclick={onexpand}>
        <Icon name={expanded ? 'minimize-2' : 'maximize-2'} size={13} />
      </button>
    {/if}
    <button class="btn icon tiny" title="Close Design Canvas" onclick={onclose}>
      <Icon name="x" size={14} />
    </button>
  </header>

  {#if session && !showLauncher}
    <div class="subbar">
      <div class="cseg" role="group" aria-label="Canvas tool">
        <button class:on={mode === 'select'} title="Select & tweak CSS (double-click to edit text)" onclick={() => (mode = 'select')}>
          <Icon name="mouse-pointer" size={12} /><span>Select</span>
        </button>
        <button class:on={mode === 'annotate'} title="Drop numbered design notes on elements" onclick={() => (mode = 'annotate')}>
          <Icon name="pin" size={12} /><span>Pin</span>
        </button>
        <button class:on={mode === 'interact'} title="Interact normally with links & buttons" onclick={() => (mode = 'interact')}>
          <Icon name="hand" size={12} /><span>Browse</span>
        </button>
      </div>

      <span class="grow"></span>

      <div class="cseg" role="group" aria-label="Viewport size">
        <button class:on={viewport === 'fill'} title="Fill panel width" onclick={() => (viewport = 'fill')}>Fill</button>
        <button class:on={viewport === 'desktop'} title="Desktop 1280px" onclick={() => (viewport = 'desktop')}>
          <Icon name="monitor" size={12} />
        </button>
        <button class:on={viewport === 'tablet'} title="Tablet 768px" onclick={() => (viewport = 'tablet')}>
          <Icon name="tablet" size={12} />
        </button>
        <button class:on={viewport === 'phone'} title="Phone 390px" onclick={() => (viewport = 'phone')}>
          <Icon name="smartphone" size={12} />
        </button>
      </div>

      {#if framework}
        <span class="fusen fw" title={pageTitle || targetLabel}>{framework}</span>
      {/if}
      {#if presetWidth && scale < 1}
        <span class="zoom mono muted">{Math.round(scale * 100)}%</span>
      {/if}
    </div>
  {/if}

  {#if error}
    <div class="err-bar">
      <span>{error}</span>
      <button class="xbtn" onclick={() => (error = '')}><Icon name="x" size={12} /></button>
    </div>
  {/if}

  <div class="workspace" class:side={sideInspector && !!selected && !!session && !showLauncher}>
    {#if !session || showLauncher}
      <div class="launcher">
        <div class="launch-card">
          <div class="launch-head">
            <Cat mood="reading" size={48} />
            <div>
              <h3 class="title">Design Canvas</h3>
              <p class="muted small">
                Inspect, tweak styles live (0 tokens), drop notes, and send surgical diffs to <strong>{agentName}</strong>.
              </p>
            </div>
          </div>

          <div class="launch-section">
            <div class="sec-row">
              <span class="sec-title">Running local dev servers</span>
              <button class="link-btn" disabled={scanning} onclick={scanTargets}>
                <Icon name="refresh-cw" size={11} />{scanning ? 'Scanning…' : 'Rescan'}
              </button>
            </div>
            {#if targets.ports.length > 0}
              <div class="chips">
                {#each targets.ports as p (p.port)}
                  <button class="chip port" onclick={() => openTarget(`localhost:${p.port}`)}>
                    <span class="mono">:{p.port}</span>
                    <span class="muted">{p.label}</span>
                  </button>
                {/each}
              </div>
            {:else}
              <p class="muted small">No local dev servers detected right now. Start Vite/Next or enter any port below:</p>
              <div class="chips">
                {#each [5173, 3000, 4321, 8080] as port (port)}
                  <button class="chip muted-chip" onclick={() => openTarget(String(port))}>
                    <span class="mono">localhost:{port}</span>
                  </button>
                {/each}
              </div>
            {/if}
          </div>

          {#if targets.files.length > 0}
            <div class="launch-section">
              <div class="sec-row">
                <span class="sec-title">Static HTML in project</span>
              </div>
              <div class="chips">
                {#each targets.files as f (f.entry)}
                  <button class="chip file" onclick={() => openTarget(f.entry)}>
                    <Icon name="file-text" size={12} />
                    <span class="mono">{f.label}</span>
                  </button>
                {/each}
              </div>
            </div>
          {/if}

          {#if session}
            <div class="launch-foot">
              <button class="btn outline small-btn" onclick={() => (showLauncher = false)}>Back to current preview</button>
            </div>
          {/if}
        </div>
      </div>
    {:else}
      <div class="stage" bind:this={stageEl}>
        {#if loading}
          <div class="loading-pill">Loading {targetLabel}…</div>
        {/if}
        <div
          class="artboard-wrap"
          style:width={presetWidth ? `${Math.round(presetWidth * scale)}px` : '100%'}
          style:height={presetWidth ? `${Math.round(frameHeight * scale)}px` : '100%'}
        >
          {#if presetWidth}
            <div class="artboard-meta mono">
              <span>{presetWidth}px</span>
              {#if scale < 1}<span>· {Math.round(scale * 100)}%</span>{/if}
            </div>
          {/if}
          <div
            class="artboard"
            class:framed={!!presetWidth}
            style:width={presetWidth ? `${presetWidth}px` : '100%'}
            style:height={presetWidth ? `${frameHeight}px` : '100%'}
            style:transform={presetWidth && scale < 1 ? `scale(${scale})` : undefined}
          >
            {#key `${session.id}-${reloadNonce}`}
              <iframe
                bind:this={iframeEl}
                src={session.fullUrl}
                title={`Design Canvas: ${targetLabel}`}
                sandbox="allow-scripts allow-forms allow-modals allow-popups allow-downloads"
              ></iframe>
            {/key}
          </div>
        </div>
      </div>

      {#if selected}
        <section class="inspector" aria-label="Element inspector">
          <div class="ins-head">
            <div class="ins-id">
              <div class="crumbs" aria-label="Element ancestry">
                {#each selected.breadcrumb as b, i (i)}
                  {#if i > 0}<span class="sep">›</span>{/if}
                  <button
                    class="crumb mono"
                    class:cur={b.depth === 0}
                    title={b.depth === 0 ? selected.selector : `Select ancestor ${b.label}`}
                    onclick={() => b.depth > 0 && sendToFrame('tofu:selectAncestor', { depth: b.depth })}
                  >
                    {b.label}
                  </button>
                {/each}
              </div>
              <div class="ins-meta">
                <span class="dim mono muted">{selected.rect.width} × {selected.rect.height}</span>
                {#if shortSourceLabel(selected.source)}
                  <span class="fusen src mono" title={selected.source?.file || ''}>{shortSourceLabel(selected.source)}</span>
                {/if}
              </div>
            </div>
            <button
              class="btn icon tiny"
              title="Deselect (Esc selects parent)"
              onclick={() => {
                selected = null
                sendToFrame('tofu:clearSelection')
              }}
            >
              <Icon name="x" size={13} />
            </button>
          </div>

          <div class="note-row">
            <span class="note-icon" title="Design note"><Icon name="pin" size={12} /></span>
            <input
              bind:this={noteInputEl}
              class="note-input"
              value={selectedChange?.note ?? ''}
              placeholder="Design note for this element (e.g. align with grid, softer hover)…"
              oninput={(e) => setNote((e.currentTarget as HTMLInputElement).value)}
            />
          </div>

          {#if selected.editableText}
            <div class="text-row">
              <div class="lbl-row">
                <span class="lbl" class:mod={!!selectedChange?.text}>Text</span>
                <span class="muted hint">or double-click on canvas</span>
                {#if selectedChange?.text}
                  <button
                    class="undo-btn"
                    title="Reset text"
                    onclick={() => {
                      if (!selected) return
                      const entry = changes[selected.selector]
                      if (!entry) return
                      const next = { ...entry }
                      delete next.text
                      changes = { ...changes, [selected.selector]: next }
                      sendToFrame('tofu:reset', { selector: selected.selector, prop: '__text__' })
                      syncPins()
                    }}
                  >
                    <Icon name="rotate-ccw" size={11} />
                  </button>
                {/if}
              </div>
              <input
                class="field-in"
                value={selectedChange?.text?.to ?? selected.text}
                oninput={(e) => setText((e.currentTarget as HTMLInputElement).value)}
              />
            </div>
          {/if}

          <div class="ins-tabs">
            <button class:on={inspectorTab === 'style'} onclick={() => (inspectorTab = 'style')}>Style &amp; Type</button>
            <button class:on={inspectorTab === 'layout'} onclick={() => (inspectorTab = 'layout')}>Spacing &amp; Layout</button>
          </div>

          <div class="ins-body">
            {#if inspectorTab === 'style'}
              <div class="prop-grid">
                <label class="prop" class:mod={isModified('fontSize')}>
                  <span>Size (px)</span>
                  <div class="ctrl">
                    <input
                      type="number"
                      min="8"
                      max="160"
                      value={pxVal(currentProp('fontSize'))}
                      oninput={(e) => setStyle('fontSize', `${(e.currentTarget as HTMLInputElement).value}px`)}
                    />
                    {#if isModified('fontSize')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('fontSize')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <label class="prop" class:mod={isModified('fontWeight')}>
                  <span>Weight</span>
                  <div class="ctrl">
                    <select
                      value={String(currentProp('fontWeight'))}
                      onchange={(e) => setStyle('fontWeight', (e.currentTarget as HTMLSelectElement).value)}
                    >
                      <option value="300">300 Light</option>
                      <option value="400">400 Regular</option>
                      <option value="500">500 Medium</option>
                      <option value="600">600 Semibold</option>
                      <option value="700">700 Bold</option>
                      <option value="800">800 Extra</option>
                    </select>
                    {#if isModified('fontWeight')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('fontWeight')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <label class="prop" class:mod={isModified('color')}>
                  <span>Text color</span>
                  <div class="ctrl color-ctrl">
                    <input
                      type="color"
                      value={/^#[0-9a-f]{6}$/i.test(currentProp('color')) ? currentProp('color') : '#1f1c18'}
                      oninput={(e) => setStyle('color', (e.currentTarget as HTMLInputElement).value)}
                    />
                    <input
                      class="mono hex"
                      value={currentProp('color')}
                      onchange={(e) => setStyle('color', (e.currentTarget as HTMLInputElement).value.trim())}
                    />
                    {#if isModified('color')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('color')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <label class="prop" class:mod={isModified('backgroundColor')}>
                  <span>Fill</span>
                  <div class="ctrl color-ctrl">
                    <input
                      type="color"
                      value={/^#[0-9a-f]{6}$/i.test(currentProp('backgroundColor')) ? currentProp('backgroundColor') : '#ffffff'}
                      oninput={(e) => setStyle('backgroundColor', (e.currentTarget as HTMLInputElement).value)}
                    />
                    <input
                      class="mono hex"
                      value={currentProp('backgroundColor')}
                      onchange={(e) => setStyle('backgroundColor', (e.currentTarget as HTMLInputElement).value.trim())}
                    />
                    <button class="mini-btn" title="Transparent background" onclick={() => setStyle('backgroundColor', 'transparent')}>∅</button>
                    {#if isModified('backgroundColor')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('backgroundColor')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <label class="prop" class:mod={isModified('borderRadius')}>
                  <span>Radius (px)</span>
                  <div class="ctrl">
                    <input
                      type="range"
                      min="0"
                      max="48"
                      value={Math.min(48, pxVal(currentProp('borderRadius')))}
                      oninput={(e) => setStyle('borderRadius', `${(e.currentTarget as HTMLInputElement).value}px`)}
                    />
                    <input
                      class="num-sm"
                      type="number"
                      min="0"
                      max="999"
                      value={pxVal(currentProp('borderRadius'))}
                      oninput={(e) => setStyle('borderRadius', `${(e.currentTarget as HTMLInputElement).value}px`)}
                    />
                    {#if isModified('borderRadius')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('borderRadius')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <label class="prop" class:mod={isModified('opacity')}>
                  <span>Opacity (%)</span>
                  <div class="ctrl">
                    <input
                      type="range"
                      min="0"
                      max="100"
                      value={Math.round(parseFloat(currentProp('opacity') || '1') * 100)}
                      oninput={(e) => setStyle('opacity', String(Number((e.currentTarget as HTMLInputElement).value) / 100))}
                    />
                    <span class="mono val-sm">{Math.round(parseFloat(currentProp('opacity') || '1') * 100)}%</span>
                    {#if isModified('opacity')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('opacity')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <div class="prop" class:mod={isModified('textAlign')}>
                  <span>Align</span>
                  <div class="seg-mini">
                    {#each ['left', 'center', 'right'] as al (al)}
                      <button class:on={currentProp('textAlign') === al} onclick={() => setStyle('textAlign', al)}>
                        {al[0].toUpperCase()}
                      </button>
                    {/each}
                    {#if isModified('textAlign')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('textAlign')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </div>

                <div class="prop" class:mod={isModified('boxShadow')}>
                  <span>Shadow</span>
                  <div class="seg-mini">
                    <button class:on={currentProp('boxShadow') === 'none'} onclick={() => applyShadowPreset('none')}>Flat</button>
                    <button class:on={currentProp('boxShadow').includes('14px')} onclick={() => applyShadowPreset('soft')}>Soft</button>
                    <button class:on={currentProp('boxShadow').includes('28px')} onclick={() => applyShadowPreset('card')}>Card</button>
                    {#if isModified('boxShadow')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('boxShadow')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </div>
              </div>
            {:else}
              <div class="prop-grid">
                <label class="prop" class:mod={isModified('display')}>
                  <span>Display</span>
                  <div class="ctrl">
                    <select value={currentProp('display')} onchange={(e) => setStyle('display', (e.currentTarget as HTMLSelectElement).value)}>
                      <option value="block">block</option>
                      <option value="flex">flex</option>
                      <option value="inline-flex">inline-flex</option>
                      <option value="grid">grid</option>
                      <option value="inline-block">inline-block</option>
                      <option value="none">none (hide)</option>
                    </select>
                    {#if isModified('display')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('display')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                <label class="prop" class:mod={isModified('gap')}>
                  <span>Gap (px)</span>
                  <div class="ctrl">
                    <input
                      type="number"
                      min="0"
                      max="160"
                      value={pxVal(currentProp('gap'))}
                      oninput={(e) => setStyle('gap', `${(e.currentTarget as HTMLInputElement).value}px`)}
                    />
                    {#if isModified('gap')}
                      <button class="undo-btn" title="Reset" onclick={() => resetStyle('gap')}><Icon name="rotate-ccw" size={11} /></button>
                    {/if}
                  </div>
                </label>

                {#if currentProp('display').includes('flex')}
                  <label class="prop" class:mod={isModified('flexDirection')}>
                    <span>Direction</span>
                    <div class="seg-mini">
                      <button class:on={currentProp('flexDirection') === 'row'} onclick={() => setStyle('flexDirection', 'row')}>Row</button>
                      <button class:on={currentProp('flexDirection') === 'column'} onclick={() => setStyle('flexDirection', 'column')}>Col</button>
                    </div>
                  </label>

                  <label class="prop" class:mod={isModified('justifyContent')}>
                    <span>Justify</span>
                    <select value={currentProp('justifyContent')} onchange={(e) => setStyle('justifyContent', (e.currentTarget as HTMLSelectElement).value)}>
                      <option value="flex-start">start</option>
                      <option value="center">center</option>
                      <option value="space-between">between</option>
                      <option value="flex-end">end</option>
                    </select>
                  </label>
                {/if}

                <div class="prop full">
                  <span>Padding (T · R · B · L px)</span>
                  <div class="quad">
                    {#each ['paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft'] as p, i (p)}
                      <input
                        class:mod-in={isModified(p)}
                        type="number"
                        min="0"
                        max="240"
                        title={['Top', 'Right', 'Bottom', 'Left'][i]}
                        value={pxVal(currentProp(p))}
                        oninput={(e) => setStyle(p, `${(e.currentTarget as HTMLInputElement).value}px`)}
                      />
                    {/each}
                  </div>
                </div>

                <div class="prop full">
                  <span>Margin (T · R · B · L px)</span>
                  <div class="quad">
                    {#each ['marginTop', 'marginRight', 'marginBottom', 'marginLeft'] as m, i (m)}
                      <input
                        class:mod-in={isModified(m)}
                        type="number"
                        min="-120"
                        max="240"
                        title={['Top', 'Right', 'Bottom', 'Left'][i]}
                        value={pxVal(currentProp(m))}
                        oninput={(e) => setStyle(m, `${(e.currentTarget as HTMLInputElement).value}px`)}
                      />
                    {/each}
                  </div>
                </div>
              </div>
            {/if}
          </div>
        </section>
      {/if}
    {/if}
  </div>

  {#if activeChanges.length > 0}
    <footer class="queue-bar">
      <div class="queue-chips">
        {#each activeChanges as item, idx (item.selector)}
          <div
            class="q-chip"
            class:sel={selected?.selector === item.selector}
            role="presentation"
            onmouseenter={() => sendToFrame('tofu:highlight', { selector: item.selector })}
            onmouseleave={() => sendToFrame('tofu:highlight', { selector: '' })}
          >
            <button class="q-jump" onclick={() => sendToFrame('tofu:selectBySelector', { selector: item.selector })}>
              <span class="hanko-num">{idx + 1}</span>
              <span class="mono">{item.label}</span>
            </button>
            <button class="q-rm" title="Revert this element" onclick={() => revertItem(item.selector)}>
              <Icon name="x" size={11} />
            </button>
          </div>
        {/each}
      </div>

      <div class="queue-actions">
        <button class="btn outline small-btn" title="Revert all live edits on canvas" onclick={revertAll}>
          <Icon name="rotate-ccw" size={12} />Reset
        </button>
        <button class="btn outline small-btn" title="Copy compact design brief" onclick={copyBrief}>
          <Icon name={copied ? 'check' : 'copy'} size={12} />{copied ? 'Copied' : 'Copy'}
        </button>
        <button
          class="btn primary small-btn"
          disabled={!canSend}
          title={canSend ? `Send surgical design diff to ${agentName}` : 'No active coding agent in this session'}
          onclick={sendBrief}
        >
          <Icon name="send" size={12} />Apply with {agentName}
        </button>
      </div>
    </footer>
  {/if}
</div>

<style>
  .canvas-pane {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
    background: var(--bg);
    color: var(--fg);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 8px 10px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-raise);
    flex: none;
  }
  .url-form {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 5px;
    border: 1px solid var(--line);
    border-radius: 6px;
    padding: 2px 4px 2px 7px;
    background: var(--bg);
  }
  .url-form:focus-within {
    border-color: var(--blue);
  }
  .stamp {
    color: var(--red);
    display: inline-flex;
    align-items: center;
  }
  .url-input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--fg);
    font-size: 12px;
    outline: none;
    padding: 3px 0;
  }
  .tiny {
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 6px;
  }
  .subbar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
    flex-wrap: wrap;
  }
  .cseg {
    display: inline-flex;
    border: 1px solid var(--line);
    border-radius: 6px;
    padding: 2px;
    background: var(--bg);
    gap: 1px;
  }
  .cseg button {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    border: 0;
    background: transparent;
    color: var(--fg-soft);
    font-size: 11.5px;
    font-weight: 600;
    padding: 3px 7px;
    border-radius: 4px;
    cursor: pointer;
  }
  .cseg button.on {
    background: var(--ink);
    color: var(--bg);
  }
  .fusen {
    font-size: 11px;
    font-weight: 700;
    padding: 2px 7px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--blue) 10%, var(--bg-raise));
    border: 1px solid color-mix(in srgb, var(--blue) 45%, var(--line));
    border-bottom: 2px solid var(--blue);
    color: var(--blue);
    white-space: nowrap;
  }
  .fusen.src {
    background: color-mix(in srgb, var(--red) 9%, var(--bg-raise));
    border-color: color-mix(in srgb, var(--red) 45%, var(--line));
    border-bottom-color: var(--red);
    color: var(--red);
    max-width: 220px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .zoom {
    font-size: 11px;
  }
  .grow {
    flex: 1;
  }
  .err-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 10px;
    background: color-mix(in srgb, var(--red) 10%, var(--bg-raise));
    border-bottom: 1px solid color-mix(in srgb, var(--red) 35%, var(--line));
    color: var(--red);
    font-size: 12px;
  }
  .xbtn {
    border: 0;
    background: none;
    color: inherit;
    cursor: pointer;
    padding: 2px;
  }

  /* Workspace: drafting grid stage + Figma-style inspector */
  .workspace {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .workspace.side {
    flex-direction: row;
  }

  .launcher {
    flex: 1;
    overflow: auto;
    padding: 20px 16px;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    background-image:
      linear-gradient(to right, var(--grid) 1px, transparent 1px),
      linear-gradient(to bottom, var(--grid) 1px, transparent 1px);
    background-size: 22px 22px;
  }
  .launch-card {
    width: 100%;
    max-width: 440px;
    background: var(--bg-raise);
    border: 1px solid var(--line);
    border-radius: 8px;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .launch-head {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .launch-head h3 {
    margin: 0 0 3px;
    font-size: 16px;
  }
  .launch-head p {
    margin: 0;
    line-height: 1.4;
  }
  .launch-section {
    display: flex;
    flex-direction: column;
    gap: 7px;
  }
  .sec-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .sec-title {
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--muted);
  }
  .link-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    border: 0;
    background: none;
    color: var(--blue);
    font-size: 11.5px;
    cursor: pointer;
    padding: 2px 4px;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .chip {
    --fold: var(--green);
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 14px 6px 10px;
    border-radius: 3px 0 3px 3px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--fold);
    clip-path: polygon(0 0, calc(100% - 8px) 0, 100% 8px, 100% 100%, 0 100%);
    background: var(--bg);
    color: var(--fg);
    font-size: 12px;
    cursor: pointer;
    transition: border-color 120ms ease, background 120ms ease;
  }
  .chip::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    width: 8px;
    height: 8px;
    background: var(--fold);
    clip-path: polygon(0 0, 0 100%, 100% 100%);
    opacity: 0.85;
  }
  .chip:hover {
    background: var(--bg-hover);
    border-color: var(--ink);
  }
  .chip.file {
    --fold: var(--blue);
  }
  .chip.muted-chip {
    --fold: var(--muted);
  }
  .launch-foot {
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }

  .stage {
    flex: 1;
    min-width: 0;
    min-height: 180px;
    position: relative;
    overflow: auto;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 12px;
    background-color: var(--bg);
    background-image:
      linear-gradient(to right, var(--grid) 1px, transparent 1px),
      linear-gradient(to bottom, var(--grid) 1px, transparent 1px);
    background-size: 22px 22px;
  }
  .loading-pill {
    position: absolute;
    top: 10px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 4;
    padding: 4px 13px 4px 10px;
    font-size: 11.5px;
    font-weight: 700;
    background: var(--bg-raise);
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--blue);
    border-radius: 3px 0 3px 3px;
    clip-path: polygon(0 0, calc(100% - 7px) 0, 100% 7px, 100% 100%, 0 100%);
  }
  .artboard-wrap {
    position: relative;
    flex: none;
  }
  .artboard-meta {
    position: absolute;
    top: -18px;
    left: 2px;
    font-size: 10.5px;
    color: var(--muted);
    display: flex;
    gap: 4px;
  }
  .artboard {
    transform-origin: top left;
    background: #fff;
    border: 1px solid var(--line);
    border-radius: 4px;
    overflow: hidden;
  }
  .artboard.framed {
    box-shadow: 0 8px 28px rgba(24, 28, 36, 0.12);
  }
  .artboard iframe {
    width: 100%;
    height: 100%;
    border: 0;
    display: block;
    background: #fff;
  }

  /* Inspector dock */
  .inspector {
    flex: none;
    max-height: 46%;
    overflow-y: auto;
    border-top: 1px solid var(--line);
    background: var(--bg-raise);
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px;
  }
  .workspace.side .inspector {
    width: 284px;
    max-height: none;
    border-top: 0;
    border-left: 1px solid var(--line);
  }
  .ins-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 6px;
  }
  .ins-id {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .crumbs {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px;
  }
  .sep {
    color: var(--muted);
    font-size: 11px;
  }
  .crumb {
    border: 0;
    background: transparent;
    color: var(--muted);
    font-size: 11.5px;
    padding: 1px 4px;
    border-radius: 4px;
    cursor: pointer;
    max-width: 140px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .crumb:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .crumb.cur {
    color: var(--fg);
    font-weight: 600;
    background: var(--bg-side);
  }
  .ins-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .dim {
    font-size: 11px;
  }
  .note-row {
    display: flex;
    align-items: center;
    gap: 6px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--red);
    border-radius: 4px;
    padding: 4px 8px;
    background: var(--bg);
  }
  .note-icon {
    color: var(--red);
    display: inline-flex;
  }
  .note-input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--fg);
    font-size: 12px;
    outline: none;
  }
  .text-row {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .lbl-row {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
  }
  .lbl {
    font-weight: 600;
    color: var(--muted);
  }
  .lbl.mod {
    color: var(--red);
  }
  .hint {
    font-size: 10.5px;
    margin-right: auto;
  }
  .field-in {
    width: 100%;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
    color: var(--fg);
    padding: 5px 8px;
    font-size: 12px;
    outline: none;
  }
  .field-in:focus {
    border-color: var(--blue);
  }
  .ins-tabs {
    display: flex;
    gap: 2px;
    border-bottom: 1px solid var(--line);
  }
  .ins-tabs button {
    border: 0;
    background: none;
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 600;
    padding: 5px 8px;
    border-bottom: 2px solid transparent;
    cursor: pointer;
  }
  .ins-tabs button.on {
    color: var(--fg);
    border-bottom-color: var(--red);
  }
  .prop-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }
  .prop {
    display: flex;
    flex-direction: column;
    gap: 3px;
    font-size: 11px;
    color: var(--muted);
  }
  .prop.full {
    grid-column: 1 / -1;
  }
  .prop.mod {
    color: var(--red);
    font-weight: 700;
  }
  .ctrl {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }
  .ctrl input[type='number'],
  .ctrl select,
  .prop select {
    flex: 1;
    min-width: 0;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
    color: var(--fg);
    padding: 3px 6px;
    font-size: 11.5px;
    outline: none;
  }
  .ctrl input[type='range'] {
    flex: 1;
    min-width: 44px;
    accent-color: var(--blue);
  }
  .num-sm {
    width: 46px;
    flex: none !important;
  }
  .val-sm {
    font-size: 11px;
    min-width: 32px;
    text-align: right;
  }
  .color-ctrl input[type='color'] {
    width: 24px;
    height: 24px;
    padding: 1px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--bg);
    cursor: pointer;
    flex: none;
  }
  .hex {
    flex: 1;
    min-width: 0;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
    color: var(--fg);
    padding: 3px 5px;
    font-size: 11px;
  }
  .mini-btn,
  .undo-btn {
    border: 1px solid var(--line);
    background: var(--bg);
    color: var(--muted);
    border-radius: 4px;
    width: 22px;
    height: 22px;
    padding: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    flex: none;
  }
  .mini-btn:hover,
  .undo-btn:hover {
    color: var(--fg);
    border-color: var(--ink);
  }
  .seg-mini {
    display: flex;
    gap: 2px;
    align-items: center;
  }
  .seg-mini button:not(.undo-btn) {
    flex: 1;
    border: 1px solid var(--line);
    background: var(--bg);
    color: var(--fg-soft);
    border-radius: 4px;
    padding: 3px 5px;
    font-size: 11px;
    cursor: pointer;
  }
  .seg-mini button.on {
    background: var(--ink);
    color: var(--bg);
    border-color: var(--ink);
  }
  .quad {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 4px;
  }
  .quad input {
    width: 100%;
    min-width: 0;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
    color: var(--fg);
    padding: 3px 5px;
    font-size: 11.5px;
    text-align: center;
  }
  .quad input.mod-in {
    border-color: var(--red);
  }

  /* Bottom Queue & Apply Footer */
  .queue-bar {
    flex: none;
    border-top: 1px solid var(--line);
    background: var(--bg-raise);
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 7px;
  }
  .queue-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    max-height: 68px;
    overflow-y: auto;
  }
  .q-chip {
    display: inline-flex;
    align-items: center;
    border: 1px solid color-mix(in srgb, var(--red) 42%, var(--line));
    border-bottom: 2px solid var(--red);
    border-radius: 4px;
    background: var(--bg);
    font-size: 11.5px;
  }
  .q-chip.sel {
    border-color: var(--red);
  }
  .q-jump {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    border: 0;
    background: transparent;
    color: var(--fg);
    padding: 3px 6px;
    cursor: pointer;
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .hanko-num {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    border-radius: 3px;
    background: var(--red);
    color: #fbf9f4;
    font-size: 10px;
    font-weight: 700;
    flex: none;
  }
  .q-rm {
    border: 0;
    background: transparent;
    color: var(--muted);
    padding: 3px 5px 3px 2px;
    cursor: pointer;
    display: inline-flex;
  }
  .q-rm:hover {
    color: var(--red);
  }
  .queue-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    justify-content: flex-end;
    flex-wrap: wrap;
  }
  .small-btn {
    height: 28px;
    padding: 0 10px;
    font-size: 12px;
  }
</style>
