<script lang="ts">
  import { Terminal, type ITheme } from '@xterm/xterm'
  import { FitAddon } from '@xterm/addon-fit'
  import '@xterm/xterm/css/xterm.css'
  import { onDestroy, onMount } from 'svelte'
  import type { Daemon } from '../api'
  import { ctrlChar } from '../keys'
  import { app } from '../state.svelte'

  let {
    api,
    session,
    agent,
    visible = true,
    ended = false,
    ctrl = $bindable(false),
  }: { api: Daemon; session: string; agent: string; visible?: boolean; ended?: boolean; ctrl?: boolean } = $props()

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

  function css(name: string) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  }

  function theme(): ITheme {
    const dark = app.isDark()
    return {
      background: css('--term-bg'),
      foreground: css('--term-fg'),
      cursor: css('--accent'),
      cursorAccent: css('--term-bg'),
      selectionBackground: dark ? '#6aa9ea44' : '#3f86d133',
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
      retry = 0
      status = 'live'
      // A fresh attach redraws the screen at the new size.
      term.reset()
      resize()
    }
    sock.onmessage = (e) => {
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
    const ro = new ResizeObserver(() => requestAnimationFrame(resize))
    ro.observe(host)
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const retheme = () => (term.options.theme = theme())
    mq.addEventListener('change', retheme)
    connect()
    return () => {
      ro.disconnect()
      mq.removeEventListener('change', retheme)
    }
  })

  // Reconnect when the page comes back (phone backgrounding, network change).
  let lastWake = app.wake
  $effect(() => {
    if (app.wake !== lastWake) {
      lastWake = app.wake
      if (!ws || ws.readyState !== WebSocket.OPEN) {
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
    border-radius: 999px;
    box-shadow: 0 0 0 1px var(--line);
  }
</style>
