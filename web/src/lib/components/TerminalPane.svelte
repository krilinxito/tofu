<script lang="ts">
  import { Terminal, type ITheme } from '@xterm/xterm'
  import { FitAddon } from '@xterm/addon-fit'
  import '@xterm/xterm/css/xterm.css'
  import { onDestroy, onMount } from 'svelte'
  import type { Daemon } from '../api'
  import { commandsFor, GROUP_LABELS, type AgentCommand } from '../commands'
  import { dialog } from '../dialog.svelte'
  import { extractAttachments, MAX_ATTACHMENT_BYTES, shouldInterceptAttachmentPaste } from '../images'
  import { ctrlChar } from '../keys'
  import { app } from '../state.svelte'
  import Icon from './Icon.svelte'

  let {
    api,
    session,
    agent,
    kind = 'shell',
    visible = true,
    ended = false,
    ctrl = $bindable(false),
  }: { api: Daemon; session: string; agent: string; kind?: string; visible?: boolean; ended?: boolean; ctrl?: boolean } = $props()

  let menuOpen = $state(false)
  const commands = $derived(commandsFor(kind, 'terminal'))

  let host: HTMLDivElement
  let term: Terminal
  let fit: FitAddon
  let ws: WebSocket | null = null
  let status = $state<'connecting' | 'live' | 'reconnecting' | 'closed'>('connecting')
  let retry = 0
  let retryTimer = 0
  let destroyed = false

  /** Sends keyboard input to the agent (used by the phone key row too). */
  export function send(data: string) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ t: 'in', d: data }))
  }
  export function focus() {
    term?.focus()
  }

  async function runTermCmd(c: AgentCommand) {
    menuOpen = false
    if (c.confirm) {
      const ok = await dialog.confirm({
        title: `Run ${c.label}?`,
        body: c.description,
        ok: `Run ${c.label}`,
        danger: true,
      })
      if (!ok) return
    }
    if (c.terminalSeq) {
      send(c.terminalSeq)
      focus()
      return
    }
    if (c.send) {
      send(c.fill ? `${c.send} ` : `${c.send}\r`)
      focus()
    }
  }

  async function pasteAttachments(files: File[]) {
    for (const file of files) {
      if (file.size > MAX_ATTACHMENT_BYTES) {
        app.notify('File is too large (25 MB max)', 'surprised')
        continue
      }
      try {
        const res = await api.uploadAttachment(session, agent, file)
        send(`${res.mention} `)
      } catch (e) {
        app.notify(e instanceof Error ? e.message : String(e), 'surprised')
      }
    }
  }

  function css(name: string) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  }

  function theme(): ITheme {
    const dark = app.isDark()
    return {
      background: css('--term-bg'),
      foreground: css('--term-fg'),
      cursor: css('--fg'),
      cursorAccent: css('--term-bg'),
      selectionBackground: dark ? '#6fa8ea44' : '#4a8ad433',
      // Softer ANSI colours that sit on cream and on grey.
      ...(dark
        ? {
            black: '#2b2b2b', red: '#e07a6c', green: '#86bb88', yellow: '#e0a943', blue: '#6aa9ea',
            magenta: '#c49ae0', cyan: '#6fc2c2', white: '#d6d3cf', brightBlack: '#6c6a67', brightRed: '#ef9486',
            brightGreen: '#a2d1a3', brightYellow: '#efc06a', brightBlue: '#8fbff2', brightMagenta: '#d7b5ef',
            brightCyan: '#8fd6d6', brightWhite: '#f4f2ef',
          }
        : {
            black: '#2b2722', red: '#b5483c', green: '#4d7f51', yellow: '#a8720f', blue: '#2f6fb3',
            magenta: '#8a4fa8', cyan: '#2d8282', white: '#d8d0c2', brightBlack: '#8a8174', brightRed: '#c95c50',
            brightGreen: '#5f9a63', brightYellow: '#c98a1b', brightBlue: '#3f86d1', brightMagenta: '#a066bd',
            brightCyan: '#3a9a9a', brightWhite: '#f5f0e6',
          }),
    }
  }

  function connect() {
    if (destroyed || ended) return
    clearTimeout(retryTimer)
    ws?.close()
    const sock = new WebSocket(api.wsURL(api.ptyPath(session, agent)), api.wsProtocols())
    sock.binaryType = 'arraybuffer'
    ws = sock
    sock.onopen = () => {
      if (ws !== sock || destroyed) {
        sock.close()
        return
      }
      retry = 0
      status = 'live'
      // A fresh attach redraws the screen at the new size.
      term.reset()
      resize()
    }
    sock.onmessage = (e) => {
      if (ws !== sock || destroyed) return
      if (e.data instanceof ArrayBuffer) term.write(new Uint8Array(e.data))
      else term.write(String(e.data))
    }
    sock.onclose = () => {
      if (ws !== sock || destroyed) return
      ws = null
      if (ended) {
        status = 'closed'
        return
      }
      status = 'reconnecting'
      retryTimer = window.setTimeout(connect, Math.min(8000, 400 * 2 ** retry++))
    }
  }

  function resize() {
    if (!visible || !host?.clientWidth) return
    try {
      fit.fit()
    } catch {
      return
    }
    if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ t: 'resize', cols: term.cols, rows: term.rows }))
  }

  onMount(() => {
    term = new Terminal({
      fontFamily: css('--font-mono'),
      fontSize: matchMedia('(max-width: 760px)').matches ? 12 : 13,
      lineHeight: 1.15,
      cursorBlink: true,
      scrollback: 5000,
      allowProposedApi: true,
      theme: theme(),
    })
    fit = new FitAddon()
    term.loadAddon(fit)
    term.open(host)
    // WebGL is faster on desktop; the DOM renderer is the fallback (DESIGN §13.2).
    import('@xterm/addon-webgl')
      .then(({ WebglAddon }) => {
        if (destroyed) return
        const gl = new WebglAddon()
        gl.onContextLoss(() => gl.dispose())
        term.loadAddon(gl)
      })
      .catch(() => {})
    term.onData((d) => {
      // The phone key row's sticky Ctrl applies to the next typed key.
      if (ctrl && d.length === 1) {
        d = ctrlChar(d)
        ctrl = false
      }
      send(d)
    })
    term.onBinary((d) => ws?.readyState === WebSocket.OPEN && ws.send(JSON.stringify({ t: 'in', d })))
    const onpaste = (e: ClipboardEvent) => {
      if (!shouldInterceptAttachmentPaste(e.clipboardData)) return
      const files = extractAttachments(e.clipboardData)
      if (!files.length) return
      e.preventDefault()
      e.stopPropagation()
      pasteAttachments(files)
    }
    const ondragover = (e: DragEvent) => {
      if (e.dataTransfer?.types?.includes('Files')) e.preventDefault()
    }
    const ondrop = (e: DragEvent) => {
      const files = extractAttachments(e.dataTransfer)
      if (!files.length) return
      e.preventDefault()
      e.stopPropagation()
      pasteAttachments(files)
    }
    host.addEventListener('paste', onpaste, true)
    host.addEventListener('dragover', ondragover)
    host.addEventListener('drop', ondrop)
    const ro = new ResizeObserver(() => requestAnimationFrame(resize))
    ro.observe(host)
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const retheme = () => (term.options.theme = theme())
    mq.addEventListener('change', retheme)
    connect()
    return () => {
      host.removeEventListener('paste', onpaste, true)
      host.removeEventListener('dragover', ondragover)
      host.removeEventListener('drop', ondrop)
      ro.disconnect()
      mq.removeEventListener('change', retheme)
    }
  })

  // Reconnect when the page comes back (phone backgrounding, network change).
  // Mobile browsers often leave a half-open socket reporting readyState === OPEN.
  let lastWake = app.wake
  $effect(() => {
    if (app.wake !== lastWake) {
      lastWake = app.wake
      if (!ended && !destroyed) {
        status = 'reconnecting'
        retry = 0
        connect()
      }
    }
  })
  $effect(() => {
    app.theme
    if (term) term.options.theme = theme()
  })
  $effect(() => {
    if (visible) requestAnimationFrame(resize)
  })
  $effect(() => {
    if (ended) {
      clearTimeout(retryTimer)
      ws?.close()
      ws = null
      status = 'closed'
    }
  })

  onDestroy(() => {
    destroyed = true
    clearTimeout(retryTimer)
    ws?.close()
    term?.dispose()
  })
</script>

<div class="pane" class:hidden={!visible}>
  <div class="term" bind:this={host}></div>
  {#if status === 'live' && !ended}
    <div class="term-tools">
      {#if kind !== 'shell'}
        <button class="pill" title="Cycle permission mode (Shift+Tab)" onclick={() => (send('\x1b[Z'), focus())}>Mode</button>
      {/if}
      <button class="pill mono" class:on={menuOpen} title="CLI commands" aria-expanded={menuOpen} onclick={() => (menuOpen = !menuOpen)}>
        <Icon name="terminal" size={12} /> /
      </button>
    </div>
    {#if menuOpen}
      <div class="t-scrim" role="presentation" onclick={() => (menuOpen = false)}></div>
      <div class="t-menu surface scroll" role="menu" aria-label="Terminal commands">
        {#each ['context', 'mode', 'workflow', 'tools', 'keys'] as const as g (g)}
          {@const groupCmds = commands.filter((c) => c.group === g)}
          {#if groupCmds.length}
            <div class="t-group label">{GROUP_LABELS[g]}</div>
            {#each groupCmds as c (c.id)}
              <button class="t-item" onclick={() => runTermCmd(c)}>
                <span class="mono t-name">{c.label}</span>
                <span class="muted t-desc">{c.description}</span>
              </button>
            {/each}
          {/if}
        {/each}
      </div>
    {/if}
  {/if}
  {#if status === 'reconnecting' || status === 'connecting'}
    <span class="status">{status === 'connecting' ? 'Connecting…' : 'Reconnecting…'}</span>
  {:else if status === 'closed'}
    <span class="status">Ended</span>
  {/if}
</div>

<style>
  .pane {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
    background: var(--term-bg);
  }
  .pane.hidden {
    display: none;
  }
  .term {
    position: absolute;
    inset: 6px 4px 4px 10px;
  }
  .term :global(.xterm-viewport) {
    scrollbar-width: thin;
    scrollbar-color: var(--line) transparent;
  }
  .status {
    position: absolute;
    top: 8px;
    right: 12px;
    font-size: 12px;
    color: var(--muted);
    background: var(--term-bg);
    padding: 2px 8px;
    border-radius: 4px;
    box-shadow: 0 0 0 1px var(--line);
  }
  .term-tools {
    position: absolute;
    top: 8px;
    right: 12px;
    z-index: 6;
    display: flex;
    align-items: center;
    gap: 4px;
    opacity: 0.72;
    transition: opacity 0.15s;
  }
  .term-tools:hover,
  .term-tools:focus-within {
    opacity: 1;
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 24px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--term-bg);
    color: var(--fg-soft);
    font-size: 11.5px;
    font-weight: 700;
  }
  .pill:hover,
  .pill.on {
    border-color: var(--ink);
    color: var(--fg);
  }
  .t-scrim {
    position: fixed;
    inset: 0;
    z-index: 19;
  }
  .t-menu {
    position: absolute;
    top: 36px;
    right: 12px;
    z-index: 20;
    width: min(320px, calc(100vw - 24px));
    max-height: min(65vh, 380px);
    padding: 6px;
    border-radius: 14px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .t-group {
    padding: 6px 8px 2px;
    font-size: 10.5px;
  }
  .t-item {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 5px 8px;
    border: 0;
    border-radius: 8px;
    background: none;
    color: var(--fg);
    font-size: 12.5px;
    text-align: left;
  }
  .t-item:hover {
    background: var(--bg-hover);
  }
  .t-name {
    flex: none;
    min-width: 86px;
    font-size: 11.5px;
    font-weight: 750;
  }
  .t-desc {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11.5px;
  }
</style>
