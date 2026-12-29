<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { agentLabel, commandOf, placeKey, serverIncompatible, sources, type Cell, type Row } from '../extensions'
  import type { ExtExport } from '../types'
  import Icon from './Icon.svelte'
  import Switch from './Switch.svelte'

  // One extension in one place: what it is, keeping it on its device, and
  // copying it there from another place after the user has seen what that
  // writes or runs (ADR 0013).
  let { row, cell, dev, onclose, ondone }: {
    row: Row
    cell: Cell
    dev: Dev // the device of `cell`
    onclose: () => void
    ondone: (devices: string[]) => void
  } = $props()

  const many = $derived(app.devices.length > 1)
  const where = (c: Cell) => `${agentLabel[c.place.agent] ?? c.place.agent}${many ? ` on ${c.place.devName}` : ''}`
  const item = $derived(cell.item)
  const srcs = $derived(sources(row, cell.place.agent).filter((c) => placeKey(c.place) !== placeKey(cell.place)))
  const receiving = $derived(!row.managed && (cell.state === 'missing' || cell.state === 'differs') && srcs.length > 0)

  let pick = $state(0)
  let ex = $state<ExtExport | null>(null)
  let values = $state<Record<string, string>>({})
  let error = $state('')
  let busy = $state(false)

  const src = $derived(srcs[Math.min(pick, srcs.length - 1)])
  $effect(() => {
    if (!receiving || !src) return
    const from = app.devices.find((d) => d.url === src.place.dev)
    ex = null
    error = ''
    if (!from || !src.item) return
    from.api
      .exportExtension(src.item)
      .then((e) => (ex = e))
      .catch((e) => (error = e instanceof Error ? e.message : String(e)))
  })

  const needs = $derived(ex?.server ? [...(ex.server.env ?? []), ...(ex.server.headers ?? [])] : [])
  const incompat = $derived(ex?.server ? serverIncompatible(ex.server, cell.place.agent) : '')
  const ready = $derived(!!ex && !incompat && needs.every((k) => (values[k] ?? '') !== ''))
  const folder = $derived(
    cell.place.agent === 'claude' ? `~/.claude/skills/${row.name}/` : `~/.gemini/config/skills/${row.name}/`,
  )
  const size = $derived(
    (ex?.files ?? []).reduce((n, f) => n + Math.floor((f.data.length * 3) / 4), 0),
  )
  const kb = (n: number) => (n < 1024 ? `${n} B` : `${Math.ceil(n / 1024)} KB`)

  async function copy() {
    if (!ex) return
    busy = true
    error = ''
    try {
      await dev.api.installExtension(cell.place.agent, row.type, row.name, {
        ...ex,
        values: needs.length ? values : undefined,
        replace: !!item,
      })
      app.notify(`${row.name} copied to ${where(cell)}`, 'happy')
      ondone([dev.url])
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  async function keep(on: boolean) {
    if (!item) return
    busy = true
    try {
      await dev.api.keepLocal(item, on)
      ondone([dev.url])
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
</script>

<svelte:window onkeydown={(e) => !e.defaultPrevented && e.key === 'Escape' && onclose()} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet surface" role="dialog" aria-label={row.name}>
  <header>
    <div class="head">
      <Icon name="puzzle" size={18} />
      <span class="mono name">{row.name}</span>
    </div>
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body">
    {#if row.description}<p class="desc">{row.description}</p>{/if}

    {#if cell.state === 'n/a'}
      <div class="incompat-box">
        <strong>Incompatible with {where(cell)}</strong>
        <p class="small">{cell.reason ?? 'This extension is not supported by this agent.'}</p>
      </div>
    {:else if item?.managed}
      <p class="muted">Claude syncs this one itself, from your account. Tofu leaves it alone.</p>
    {:else if item && !receiving}
      <p class="muted">{where(cell)} has it.</p>
    {/if}

    {#if item && !item.managed}
      <Switch label="Keep on this device only" on={item.local} {busy} onchange={keep}>
        It's then never offered to other devices or agents.
      </Switch>
    {/if}

    {#if receiving}
      <div class="copy">
        <div class="title">
          <Icon name={item ? 'refresh-cw' : 'download'} size={15} />
          <span>{item ? `Replace the one ${where(cell)} has` : `Copy to ${where(cell)}`}</span>
        </div>
        {#if srcs.length > 1}
          <label class="from">
            From
            <select class="field" bind:value={pick}>
              {#each srcs as s, i (i)}
                <option value={i}>{where(s)}{s.state === 'differs' ? ' (other version)' : ''}</option>
              {/each}
            </select>
          </label>
        {:else if src}
          <p class="muted small">From {where(src)}.</p>
        {/if}

        {#if !ex && !error}
          <p class="muted small">Reading it…</p>
        {:else if ex?.files}
          <p class="small">
            Writes {ex.files.length} file{ex.files.length === 1 ? '' : 's'} ({kb(size)}) to <span class="mono">{folder}</span>
          </p>
          <ul class="files mono">
            {#each ex.files.slice(0, 8) as f (f.path)}<li>{f.path}</li>{/each}
            {#if ex.files.length > 8}<li class="muted">and {ex.files.length - 8} more</li>{/if}
          </ul>
          {#if item}<p class="muted small">The folder there now is moved to Tofu's backups first.</p>{/if}
        {:else if ex && incompat}
          <div class="incompat-box">
            <strong>Incompatible with {where(cell)}</strong>
            <p class="small">{incompat}</p>
          </div>
        {:else if ex}
          <p class="small">Runs on {dev.name}:</p>
          <pre class="cmd">{commandOf(cell.place.agent, row.type, row.name, ex).join('\n')}</pre>
          {#if ex.server}
            <p class="muted small">
              {ex.server.transport === 'stdio'
                ? `Starts ${ex.server.command} when the agent needs it.`
                : `Connects to ${ex.server.url}.`}
              {#if item}It replaces the server of that name.{/if}
            </p>
          {/if}
          {#if needs.length}
            <p class="small">Values aren't copied between devices. Type them for this one:</p>
            {#each needs as k (k)}
              <label class="value">
                <span class="mono">{k}</span>
                <input class="field" type="password" autocomplete="off" bind:value={values[k]} />
              </label>
            {/each}
          {/if}
        {/if}
        <p class="warn small">
          <Icon name="target" size={14} />
          An extension runs with the agent's access to your files. Copy only what you trust. Running agents pick it up when they restart.
        </p>
      </div>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    <span class="grow"></span>
    <button class="btn" onclick={onclose}>{receiving ? 'Cancel' : 'Close'}</button>
    {#if receiving}
      <button class="btn primary" disabled={busy || !ready} onclick={copy}>{item ? 'Replace' : 'Copy'}</button>
    {/if}
  </footer>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: var(--z-sheet, 120);
  }
  .sheet {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
    top: 10vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(520px, calc(100vw - 24px));
    max-height: 84vh;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
  }
  @media (max-width: 760px) {
    .sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 94dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 14px 12px 6px 18px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .name {
    font-weight: 700;
    font-size: 15px;
    word-break: break-all;
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 4px 20px 4px;
  }
  p {
    margin: 0;
    line-height: 1.45;
  }
  .desc {
    color: var(--fg-soft);
  }
  .copy {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-top: 12px;
    border-top: 1px solid var(--line);
  }
  .title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 700;
  }
  .from,
  .value {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .from .field,
  .value .field {
    flex: 1;
    height: 34px;
  }
  .value .mono {
    min-width: 110px;
    font-size: 12.5px;
  }
  .files {
    margin: 0;
    padding: 8px 12px;
    list-style: none;
    border-radius: 10px;
    background: var(--bg-hover);
    font-size: 12px;
    line-height: 1.6;
    max-height: 160px;
    overflow: auto;
  }
  .cmd {
    margin: 0;
    padding: 8px 12px;
    border-radius: 10px;
    background: var(--bg-hover);
    font-size: 12px;
    white-space: pre-wrap;
    word-break: break-all;
  }
  .small {
    font-size: 12.5px;
  }
  .warn {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    color: var(--fg-soft);
  }
  .warn :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  .incompat-box {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid var(--line);
    background: var(--bg-hover);
    color: var(--fg-soft);
  }
  .incompat-box strong {
    color: var(--fg);
    font-size: 13px;
  }
  footer {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 38px;
  }
  .grow {
    flex: 1;
  }
</style>
