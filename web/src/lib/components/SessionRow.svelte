<script lang="ts">
  import { formatWakeTime, snoozeUntilPreset, type SnoozePreset } from '../inboxSidebar'
  import { app } from '../state.svelte'
  import { ago, kindLabel, liveAgents, sessionDoing, sessionStatus, sessionTitle, sessionWaits, summarizeAgents, inBackground, type DeviceSession } from '../sessions'
  import AgentIcon from './AgentIcon.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'

  // One session in a list (sidebar, a project's sessions): title, its agents,
  // where it is, and quiet hover triage controls for live sessions (ADR 0039).
  let {
    s,
    project = false,
    device = false,
    showWake = false,
    triage = false,
  }: {
    s: DeviceSession
    project?: boolean
    device?: boolean
    showWake?: boolean
    triage?: boolean
  } = $props()

  const active = $derived(app.route.name === 'session' && app.route.device === s.device && app.route.id === s.id)
  const away = $derived(!s.ended_at && app.dev(s.device)?.online === false)
  const devName = $derived(device ? (app.dev(s.device)?.name ?? '') : '')
  const kinds = $derived(
    summarizeAgents(s.ended_at ? s.agents.filter((a) => a.kind !== 'shell') : liveAgents(s), away),
  )
  const status = $derived(s.ended_at || away ? null : sessionStatus(s))
  const canTriage = $derived(triage && !s.ended_at && !away)
  const isSnoozed = $derived(!!s.snoozed_until && s.snoozed_until > Math.floor(Date.now() / 1000))

  let snoozeOpen = $state(false)
  let snoozeBtn = $state<HTMLButtonElement>()
  let snoozeStyle = $state('')
  let busy = $state(false)

  function placeSnoozeMenu() {
    if (!snoozeBtn) return
    const r = snoozeBtn.getBoundingClientRect()
    const w = 140
    const menuH = isSnoozed ? 148 : 112
    const left = Math.max(8, Math.min(r.right - w, window.innerWidth - w - 8))
    const openUp = r.bottom + 4 + menuH > window.innerHeight - 8 && r.top - 4 - menuH > 8
    const top = openUp ? r.top - 4 - menuH : Math.min(r.bottom + 4, window.innerHeight - menuH - 8)
    snoozeStyle = `top:${Math.round(top)}px;left:${Math.round(left)}px;min-width:${w}px;`
  }

  $effect(() => {
    if (!snoozeOpen) return
    placeSnoozeMenu()
    const sync = () => placeSnoozeMenu()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        e.preventDefault()
        e.stopPropagation()
        snoozeOpen = false
      }
    }
    window.addEventListener('resize', sync)
    window.addEventListener('scroll', sync, true)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('resize', sync)
      window.removeEventListener('scroll', sync, true)
      window.removeEventListener('keydown', onKey)
    }
  })

  const open = () => {
    snoozeOpen = false
    app.route = { name: 'session', device: s.device, id: s.id }
  }

  async function patch(p: { pinned?: boolean; snoozed_until?: number; settled?: boolean }) {
    if (busy) return
    busy = true
    snoozeOpen = false
    try {
      await app.triageSession(s.device, s.id, p)
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      busy = false
    }
  }

  function snooze(preset: SnoozePreset) {
    patch({ snoozed_until: snoozeUntilPreset(preset) })
  }
</script>

<div class="row-wrap" class:can-triage={canTriage} class:menu-open={snoozeOpen}>
  <button class="row" class:active class:ended={!!s.ended_at} class:settled={!!s.settled} onclick={open}>
    <Dot state={s.state} attention={s.agents.some((a) => a.attention)} waiting={sessionWaits(s) ? 'Waiting for its team' : ''} background={liveAgents(s).some((a) => inBackground(a).length > 0)} doing={s.ended_at ? '' : sessionDoing(s)} {away} />
    <span class="main">
      <span class="name">{sessionTitle(s)}</span>
      <span class="meta">
        {#each kinds as g (g.kind)}
          <span
            class="kind"
            class:busy={g.busy}
            title={g.count > 1 ? `${kindLabel[g.kind] ?? g.kind} ×${g.count}` : (kindLabel[g.kind] ?? g.kind)}
          >
            <AgentIcon kind={g.kind} size={13} busy={g.busy} />
            {#if g.count > 1}<span class="kcnt mono">×{g.count}</span>{/if}
          </span>
        {/each}
        {#if status}<span class="status {status.tone}" title={sessionDoing(s) || undefined}>{status.text}</span>{/if}
        {#if project}<span class="where muted">{s.project}</span>{/if}
        {#if devName}<span class="where muted">{devName}</span>{/if}
      </span>
    </span>
    <span class="right-meta">
      {#if s.pinned && !canTriage}
        <span class="pin-mark muted" title="Pinned"><Icon name="pin" size={11} /></span>
      {/if}
      <span class="age muted">
        {#if showWake && s.snoozed_until}
          {formatWakeTime(s.snoozed_until)}
        {:else}
          {ago(s.ended_at ?? s.updated_at)}
        {/if}
      </span>
    </span>
  </button>

  {#if canTriage}
    <div class="quick" role="group" aria-label="Session triage">
      <button
        type="button"
        class="qbtn"
        class:on={!!s.pinned}
        disabled={busy}
        title={s.pinned ? 'Unpin session' : 'Pin session'}
        aria-label={s.pinned ? 'Unpin session' : 'Pin session'}
        onclick={(e) => (e.stopPropagation(), patch({ pinned: !s.pinned }))}
      >
        <Icon name="pin" size={12} />
      </button>
      <button
        bind:this={snoozeBtn}
        type="button"
        class="qbtn"
        class:on={isSnoozed}
        disabled={busy}
        title={isSnoozed ? 'Change when it comes back' : 'Hide until later'}
        aria-label="Snooze session"
        aria-expanded={snoozeOpen}
        onclick={(e) => (e.stopPropagation(), (snoozeOpen = !snoozeOpen))}
      >
        <Icon name="clock" size={12} />
      </button>
      <button
        type="button"
        class="qbtn"
        class:on={!!s.settled}
        disabled={busy}
        title={s.settled ? 'Put it back in the list' : 'Mark as done'}
        aria-label={s.settled ? 'Put it back in the list' : 'Mark as done'}
        onclick={(e) => (e.stopPropagation(), patch({ settled: !s.settled }))}
      >
        <Icon name={s.settled ? 'archive-restore' : 'check'} size={12} />
      </button>
    </div>

    {#if snoozeOpen}
      <button
        type="button"
        class="snz-scrim"
        aria-label="Close snooze menu"
        onclick={(e) => (e.stopPropagation(), (snoozeOpen = false))}
      ></button>
      <div class="snz-menu surface" role="menu" style={snoozeStyle}>
        <button type="button" role="menuitem" onclick={() => snooze('15m')}>15 min</button>
        <button type="button" role="menuitem" onclick={() => snooze('1h')}>1 hour</button>
        <button type="button" role="menuitem" onclick={() => snooze('tomorrow9')}>Tomorrow 9:00</button>
        {#if isSnoozed}
          <button type="button" role="menuitem" class="wake" onclick={() => patch({ snoozed_until: 0 })}>Wake now</button>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .row-wrap {
    position: relative;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px 10px;
    border: 0;
    border-radius: 10px;
    background: none;
    text-align: left;
  }
  .row-wrap:hover .row,
  .row-wrap.menu-open .row {
    background: var(--bg-hover);
  }
  .row.active {
    background: var(--bg-active);
  }
  .row.ended .name,
  .row.settled .name {
    color: var(--fg-soft);
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .name {
    font-weight: 650;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
  }
  .kind {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex: none;
    color: var(--fg-soft);
  }
  .kcnt {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--muted);
    letter-spacing: -0.02em;
  }
  .kind.busy {
    color: var(--blue);
  }
  .kind.busy .kcnt {
    color: var(--blue);
  }
  .status {
    flex: none;
    font-weight: 650;
    color: var(--fg-soft);
  }
  .status.ask {
    color: var(--amber);
  }
  .status.done {
    color: var(--green);
  }
  .status.bad {
    color: var(--red);
  }
  .where {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .right-meta {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    align-self: flex-start;
    padding-top: 1px;
    flex: none;
  }
  .pin-mark {
    display: inline-flex;
    opacity: 0.7;
  }
  .age {
    font-size: 11.5px;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .quick {
    position: absolute;
    right: 6px;
    top: 50%;
    transform: translateY(-50%);
    display: none;
    align-items: center;
    gap: 1px;
    padding: 2px;
    border-radius: 7px;
    background: var(--bg-hover);
  }
  .row-wrap:hover .quick,
  .row-wrap:focus-within .quick,
  .row-wrap.menu-open .quick {
    display: flex;
  }
  .row-wrap.can-triage:hover .row,
  .row-wrap.can-triage:focus-within .row,
  .row-wrap.can-triage.menu-open .row {
    padding-right: 88px;
  }
  .row-wrap.can-triage:hover .right-meta,
  .row-wrap.can-triage:focus-within .right-meta,
  .row-wrap.can-triage.menu-open .right-meta {
    display: none;
  }
  .row.active + .quick {
    background: var(--bg-active);
  }
  .qbtn {
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg-soft);
  }
  .qbtn:hover {
    background: var(--bg-raise);
    color: var(--fg);
  }
  .qbtn.on {
    color: var(--ink);
  }
  .snz-scrim {
    position: fixed;
    inset: 0;
    z-index: calc(var(--z-popover, 110) - 1);
    border: 0;
    background: transparent;
  }
  .snz-menu {
    position: fixed;
    z-index: var(--z-popover, 110);
    min-width: 140px;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .snz-menu button {
    padding: 6px 10px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg);
    font-size: 12.5px;
    font-weight: 550;
    text-align: left;
  }
  .snz-menu button:hover {
    background: var(--bg-hover);
  }
  .snz-menu button.wake {
    border-top: 1px solid var(--line);
    margin-top: 2px;
    padding-top: 7px;
    border-radius: 0 0 6px 6px;
    color: var(--fg-soft);
  }
</style>
