<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { completeRemoteHandoff, dispatchRemoteHandoff, findTargetDevice, isActionableRemote } from '../relay'
  import { ago } from '../sessions'
  import { ORCHESTRATOR } from '../team'
  import { clampPos, teamLayout } from '../teamLayout.svelte'
  import type { Handoff, Session } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Icon from './Icon.svelte'

  // Floating, draggable card for actionable orchestra notifications on this
  // session (Claude handoff approvals, remote dispatches, temporary team start
  // requests). Always reachable even when the node graph is collapsed, and
  // clamped within the viewport so it can never go off-screen.
  let { dev, s }: { dev: Dev; s: Session } = $props()

  const handoffs = $derived(s.handoffs ?? [])
  const waiting = $derived(handoffs.filter((h) => h.state === 'approval'))
  const remoteOpen = $derived(handoffs.filter(isActionableRemote))
  const teamReq = $derived(s.team_request?.state === 'pending' ? s.team_request : null)
  const total = $derived(waiting.length + remoteOpen.length + (teamReq ? 1 : 0))

  const memberOf = (role: string) => s.team?.members.find((m) => m.role === role)
  const roleName = (r: string) => (r ? r[0].toUpperCase() + r.slice(1) : '')

  let card = $state<HTMLDivElement>()
  let editing = $state<Record<string, string>>({})
  let showBrief = $state<Record<string, boolean>>({})
  let busyMap = $state<Record<string, boolean>>({})
  let error = $state('')
  let dragging = $state(false)
  let vw = $state(typeof window !== 'undefined' ? window.innerWidth : 1280)
  let vh = $state(typeof window !== 'undefined' ? window.innerHeight : 800)

  $effect(() => {
    const onResize = () => {
      vw = window.innerWidth
      vh = window.innerHeight
      if (teamLayout.alertsPos && card) {
        const r = card.getBoundingClientRect()
        const clamped = clampPos(teamLayout.alertsPos, r.width || 360, r.height || 200, vw, vh)
        if (clamped.x !== teamLayout.alertsPos.x || clamped.y !== teamLayout.alertsPos.y) {
          teamLayout.setAlertsPos(clamped)
        }
      }
    }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  })

  // Clamp saved position when card opens or changes size.
  const posStyle = $derived.by(() => {
    if (app.narrow || !teamLayout.alertsPos) return ''
    const w = card?.offsetWidth || (teamLayout.alertsCollapsed ? 180 : 380)
    const h = card?.offsetHeight || (teamLayout.alertsCollapsed ? 44 : 260)
    const c = clampPos(teamLayout.alertsPos, w, h, vw, vh)
    return `left: ${c.x}px; top: ${c.y}px; right: auto; bottom: auto;`
  })

  function startDrag(e: PointerEvent) {
    if (app.narrow || e.button !== 0 || !card) return
    if ((e.target as HTMLElement).closest('button, input, textarea')) return
    e.preventDefault()
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const rect = card.getBoundingClientRect()
    const ox = rect.left
    const oy = rect.top
    const x0 = e.clientX
    const y0 = e.clientY
    dragging = true
    const move = (m: PointerEvent) => {
      const r = card!.getBoundingClientRect()
      teamLayout.setAlertsPos(clampPos({ x: ox + (m.clientX - x0), y: oy + (m.clientY - y0) }, r.width, r.height, window.innerWidth, window.innerHeight))
    }
    const up = () => {
      dragging = false
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
    }
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
  }

  async function answer(h: Handoff, ok: boolean) {
    if (busyMap[h.id]) return
    busyMap[h.id] = true
    error = ''
    try {
      await dev.api.approveHandoff(s.id, h.id, ok, ok ? editing[h.id] : undefined)
      delete editing[h.id]
      await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      delete busyMap[h.id]
    }
  }

  async function dispatchRemote(h: Handoff, target: Dev) {
    if (busyMap[h.id]) return
    busyMap[h.id] = true
    error = ''
    try {
      await dispatchRemoteHandoff(dev, s, h, target)
      await Promise.all([app.refreshDev(dev), app.refreshDev(target)])
      app.notify(`Dispatched ${roleName(h.role)} to ${target.name}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      delete busyMap[h.id]
    }
  }

  async function syncRemote(h: Handoff, target: Dev) {
    if (busyMap[h.id]) return
    busyMap[h.id] = true
    error = ''
    try {
      const done = await completeRemoteHandoff(dev, s, h, target)
      await app.refreshDev(dev)
      if (done) app.notify(`Synced reply from ${target.name}`, 'happy')
      else app.notify(`${roleName(h.role)} on ${target.name} is still working`, 'loaf')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      delete busyMap[h.id]
    }
  }

  async function decideTeamStart(approve: boolean, alwaysAuto = false) {
    if (!teamReq || busyMap.team_req) return
    busyMap.team_req = true
    error = ''
    try {
      await dev.api.approveTeamStart(s.id, approve, alwaysAuto)
      await app.refreshDev(dev)
      app.notify(
        approve
          ? alwaysAuto
            ? `Activated “${teamReq.blueprint}” and enabled auto-start`
            : `Activated temporary team “${teamReq.blueprint}”`
          : 'Declined temporary team',
        approve ? 'happy' : 'loaf',
      )
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      delete busyMap.team_req
    }
  }
</script>

{#if total > 0}
  <div
    bind:this={card}
    class="float-alerts surface"
    class:narrow={app.narrow}
    class:collapsed={teamLayout.alertsCollapsed}
    class:dragging
    style={posStyle}
    role="region"
    aria-label="Team approvals and notifications"
  >
    <div
      class="fhead"
      role="presentation"
      title={app.narrow ? undefined : 'Drag to move anywhere'}
      onpointerdown={startDrag}
      ondblclick={() => !app.narrow && teamLayout.setAlertsPos(null)}
    >
      {#if !app.narrow}<span class="grip"><Icon name="grip-horizontal" size={14} /></span>{/if}
      <span class="badge mono">{total}</span>
      <strong>{total === 1 ? 'Action needed' : 'Actions needed'}</strong>
      <span class="grow"></span>
      {#if !app.narrow && teamLayout.alertsPos}
        <button class="ibtn" title="Reset position" onclick={() => teamLayout.setAlertsPos(null)}>
          <Icon name="refresh-cw" size={12} />
        </button>
      {/if}
      <button
        class="ibtn"
        title={teamLayout.alertsCollapsed ? 'Expand approvals' : 'Minimize to pill'}
        aria-expanded={!teamLayout.alertsCollapsed}
        onclick={() => (teamLayout.alertsCollapsed = !teamLayout.alertsCollapsed)}
      >
        <Icon name={teamLayout.alertsCollapsed ? 'chevron-down' : 'minus'} size={13} />
      </button>
    </div>

    {#if !teamLayout.alertsCollapsed}
      <div class="fbody scroll">
        {#if teamReq}
          <div class="item amber">
            <div class="ahead">
              <Icon name="network" size={14} />
              <span>Activate <b>“{teamReq.blueprint}”</b>?</span>
              <span class="muted small">{ago(teamReq.at)}</span>
            </div>
            {#if teamReq.reason}<p class="text">{teamReq.reason}</p>{/if}
            <div class="roles muted small">
              {#each teamReq.team.members.filter((m) => m.role !== 'orchestrator') as m (m.role)}
                <span class="rchip"><AgentIcon kind={m.kind} size={12} /> {m.role}</span>
              {/each}
            </div>
            <div class="actions">
              <button class="btn primary" disabled={!!busyMap.team_req} onclick={() => decideTeamStart(true)}>Approve</button>
              <button class="btn" disabled={!!busyMap.team_req} onclick={() => decideTeamStart(true, true)}>Always allow</button>
              <button class="btn" disabled={!!busyMap.team_req} onclick={() => decideTeamStart(false)}>Decline</button>
            </div>
          </div>
        {/if}

        {#each waiting as h (h.id)}
          <div class="item amber">
            <div class="ahead">
              <Icon name={h.reason === 'review_cap' ? 'triangle-alert' : 'send'} size={14} />
              <span><b>{roleName(h.by || ORCHESTRATOR)}</b> → <b>{roleName(h.role)}</b></span>
              {#if h.reason === 'review_cap'}<span class="muted small">review cap reached</span>{/if}
              <span class="muted small">{ago(h.at)}</span>
            </div>
            {#if editing[h.id] !== undefined}
              <textarea class="field" rows="4" bind:value={editing[h.id]}></textarea>
            {:else}
              <p class="text">{h.text}</p>
            {/if}
            {#if !h.to && memberOf(h.role)?.brief}
              <button class="linkish" aria-expanded={!!showBrief[h.id]} onclick={() => (showBrief[h.id] = !showBrief[h.id])}>
                <Icon name={showBrief[h.id] ? 'chevron-down' : 'chevron-right'} size={12} /> New {h.role} gets its role brief first
              </button>
              {#if showBrief[h.id]}<pre class="rbrief">{memberOf(h.role)?.brief}</pre>{/if}
            {/if}
            <div class="actions">
              <button class="btn primary" disabled={!!busyMap[h.id]} onclick={() => answer(h, true)}>Send</button>
              {#if editing[h.id] === undefined}
                <button class="btn" onclick={() => (editing[h.id] = h.text)}>Edit</button>
              {:else}
                <button class="btn" onclick={() => delete editing[h.id]}>Cancel</button>
              {/if}
              <button class="btn" disabled={!!busyMap[h.id]} onclick={() => answer(h, false)}>Don't send</button>
            </div>
          </div>
        {/each}

        {#each remoteOpen as h (h.id)}
          {@const target = h.device ? findTargetDevice(app.devices, h.device) : undefined}
          {@const dispatched = !!h.remote_session && h.state !== 'remote'}
          <div class="item blue">
            <div class="ahead">
              <Icon name="laptop" size={14} />
              <span><b>{roleName(h.by || ORCHESTRATOR)}</b> → <b>{roleName(h.role)}</b></span>
              <span class="rroute" class:offline={!target}>{dev.name} → {target ? target.name : h.device || 'remote'}</span>
              <span class="muted small">{ago(h.at)}</span>
            </div>
            {#if !target}
              <p class="rwarn"><Icon name="triangle-alert" size={13} /> Target “{h.device || 'unknown'}” is offline or not paired.</p>
            {/if}
            <p class="text">{h.text}</p>
            <div class="actions">
              {#if !dispatched}
                <button class="btn primary" disabled={!target || !!busyMap[h.id]} onclick={() => target && dispatchRemote(h, target)}>
                  Dispatch to {target ? target.name : h.device || 'target'}
                </button>
              {:else}
                <button class="btn primary" disabled={!target || !!busyMap[h.id]} onclick={() => target && syncRemote(h, target)}>
                  Sync reply
                </button>
                {#if target && h.remote_session}
                  <button class="btn" onclick={() => (app.route = { name: 'session', device: target.url, id: h.remote_session! })}>
                    Open remote
                  </button>
                {/if}
              {/if}
            </div>
          </div>
        {/each}

        {#if error}<p class="error">{error}</p>{/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .float-alerts {
    position: fixed;
    z-index: var(--z-float, 40);
    right: 18px;
    bottom: 78px;
    width: min(410px, calc(100vw - 24px));
    max-height: min(68vh, 540px);
    display: flex;
    flex-direction: column;
    border: var(--stroke) solid var(--amber);
    border-radius: 16px;
    box-shadow: 0 12px 32px #00000028;
    overflow: hidden;
  }
  .float-alerts.collapsed {
    width: auto;
    min-width: 186px;
  }
  .float-alerts.dragging {
    user-select: none;
    box-shadow: 0 16px 40px #00000038;
  }
  .float-alerts.narrow {
    left: 10px;
    right: 10px;
    bottom: calc(10px + env(safe-area-inset-bottom));
    width: auto;
    max-height: 62dvh;
  }
  .fhead {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 8px 10px;
    background: color-mix(in srgb, var(--amber) 14%, var(--bg-raise));
    border-bottom: 1px solid var(--line);
    font-size: 12.5px;
    cursor: grab;
    touch-action: none;
  }
  .float-alerts.collapsed .fhead {
    border-bottom: 0;
  }
  .float-alerts.dragging .fhead {
    cursor: grabbing;
  }
  .float-alerts.narrow .fhead {
    cursor: default;
  }
  .grip {
    display: inline-flex;
    color: var(--muted);
  }
  .badge {
    display: inline-grid;
    place-items: center;
    min-width: 20px;
    height: 20px;
    padding: 0 6px;
    border-radius: 3px;
    background: var(--amber);
    color: #fff;
    font-size: 11px;
    font-weight: 800;
  }
  .grow {
    flex: 1;
  }
  .ibtn {
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    border-radius: 8px;
    background: none;
    color: var(--fg-soft);
  }
  .ibtn:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .fbody {
    flex: 1;
    min-height: 0;
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    overflow-y: auto;
  }
  .item {
    padding: 9px 11px;
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--bg);
    font-size: 12.5px;
  }
  .item.amber {
    border-color: color-mix(in srgb, var(--amber) 55%, var(--line));
  }
  .item.blue {
    border-color: color-mix(in srgb, var(--blue) 55%, var(--line));
  }
  .ahead {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    color: var(--fg);
  }
  .ahead .small {
    margin-left: auto;
  }
  .text {
    margin: 6px 0;
    max-height: 150px;
    overflow: auto;
    white-space: pre-wrap;
    color: var(--fg);
    font-size: 12.5px;
  }
  textarea {
    width: 100%;
    margin: 6px 0;
    padding: 7px 9px;
    resize: vertical;
  }
  .roles {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    margin: 6px 0;
  }
  .rchip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 7px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--bg-raise);
    color: var(--fg);
  }
  .linkish {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-bottom: 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 11.5px;
  }
  .rbrief {
    margin: 4px 0 6px;
    padding: 6px 8px;
    max-height: 140px;
    overflow: auto;
    white-space: pre-wrap;
    font-size: 11px;
    border-radius: 8px;
    background: var(--bg-hover);
  }
  .rroute {
    padding: 1px 6px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 10.5px;
    font-weight: 650;
  }
  .rroute.offline {
    border-color: color-mix(in srgb, var(--red) 50%, var(--line));
    color: var(--red);
  }
  .rwarn {
    display: flex;
    align-items: center;
    gap: 5px;
    margin: 6px 0 0;
    color: var(--red);
    font-size: 11.5px;
    font-weight: 650;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 6px;
  }
  .actions .btn {
    height: 29px;
    padding: 0 12px;
    font-size: 12px;
  }
  .small {
    font-size: 11px;
  }
  .error {
    margin: 0;
    color: var(--red);
    font-size: 12px;
  }
</style>
