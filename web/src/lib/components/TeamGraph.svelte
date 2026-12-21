<script lang="ts">
  import type { Snippet } from 'svelte'
  import { MAX_MEMBERS, NODE_H, NODE_W, ORCHESTRATOR, canReport, leadOf } from '../team'
  import type { Member } from '../types'
  import Icon from './Icon.svelte'

  export type EdgeState = 'working' | 'returning' | 'approval' | 'needs_input'
  export interface EdgeActivity {
    state: EdgeState
    label?: string
    title?: string
    count?: number
  }
  export type NodeLiveState = 'working' | 'needs_input' | 'waiting' | 'done'

  // A team's org chart as an interactive node graph (ADR 0025, ADR 0028):
  // zoom, pan, fit-to-view, fullscreen expand, top/bottom ports, live
  // animated task-flow packets & midpoint labels, double-click to add, and
  // quick per-node actions (+ child, duplicate, delete).
  let {
    members,
    selected = '',
    editable = false,
    height = NODE_H,
    minHeight = 260,
    label = 'Team chart',
    activeEdges,
    nodeStates,
    onselect,
    onmove,
    onconnect,
    onaddchild,
    onaddat,
    onduplicate,
    onremove,
    node,
  }: {
    members: Member[]
    selected?: string
    editable?: boolean
    height?: number
    minHeight?: number
    label?: string
    /** Live handoff edge states keyed by `${lead}>${report}`. */
    activeEdges?: Record<string, EdgeActivity | 'working' | 'approval'>
    /** Optional live visual state per role for pulsing node rings. */
    nodeStates?: Record<string, NodeLiveState>
    onselect?: (role: string) => void
    onmove?: (role: string, x: number, y: number) => void
    onconnect?: (lead: string, report: string) => void
    onaddchild?: (lead: string) => void
    onaddat?: (x: number, y: number) => void
    onduplicate?: (role: string) => void
    onremove?: (role: string) => void
    node: Snippet<[Member]>
  } = $props()

  const uid = `tg-${Math.random().toString(36).slice(2, 7)}`
  const PAD = 24
  const MIN_ZOOM = 0.45
  const MAX_ZOOM = 1.6

  let viewport = $state<HTMLDivElement>()
  let scale = $state(1)
  let pan = $state({ x: 0, y: 0 })
  let expanded = $state(false)

  // Linking can start from a lead's bottom output port ('out') or from a
  // report's top input port ('in', dragging up to a new lead).
  let link = $state<{ dir: 'out' | 'in'; role: string; x: number; y: number; over: string } | null>(null)
  let drag: { role: string; px: number; py: number; x: number; y: number; moved: boolean } | null = null
  let panning = $state<{ px: number; py: number; ox: number; oy: number } | null>(null)

  const at = (role: string) => members.find((m) => m.role === role)
  const bounds = $derived.by(() => {
    if (!members.length) return { minX: 0, minY: 0, maxX: NODE_W + PAD * 2, maxY: height + PAD * 2 }
    const xs = members.map((m) => m.x ?? 0)
    const ys = members.map((m) => m.y ?? 0)
    return {
      minX: Math.min(...xs),
      minY: Math.min(...ys),
      maxX: Math.max(...xs) + NODE_W,
      maxY: Math.max(...ys) + height,
    }
  })
  const canvasW = $derived(Math.max(520, bounds.maxX + PAD * 2))
  const canvasH = $derived(Math.max(minHeight, bounds.maxY + PAD * 2 + (editable ? 20 : 0)))

  const edges = $derived(
    members.flatMap((m, idx) => {
      const lead = at(leadOf(m))
      if (!lead) return []
      const key = `${lead.role}>${m.role}`
      const raw = activeEdges?.[key]
      const act: EdgeActivity | null = !raw ? null : typeof raw === 'string' ? { state: raw } : raw
      const geom = curve(lead, m)
      return [
        {
          id: `${uid}-e-${idx}`,
          key,
          d: geom.d,
          mx: geom.mx,
          my: geom.my,
          state: act?.state ?? '',
          label: act?.label ?? '',
          title: act?.title ?? act?.label ?? '',
          count: act?.count ?? 0,
        },
      ]
    }),
  )

  function curve(a: Member, b: Member) {
    const x1 = (a.x ?? 0) + NODE_W / 2
    const y1 = (a.y ?? 0) + height
    const x2 = (b.x ?? 0) + NODE_W / 2
    const y2 = b.y ?? 0
    const dy = Math.max(32, Math.abs(y2 - y1) * 0.5)
    // Cubic Bezier midpoint at t = 0.5:
    // B(0.5) = 0.125*P0 + 0.375*P1 + 0.375*P2 + 0.125*P3
    const mx = (x1 + x2) / 2
    const my = (y1 + y2) / 2
    return { d: `M${x1},${y1} C${x1},${y1 + dy} ${x2},${y2 - dy} ${x2},${y2}`, mx, my }
  }

  function markerEnd(state: string) {
    switch (state) {
      case 'working':
        return `url(#${uid}-arr-work)`
      case 'returning':
        return `url(#${uid}-arr-ret)`
      case 'approval':
      case 'needs_input':
        return `url(#${uid}-arr-appr)`
      default:
        return `url(#${uid}-arr-def)`
    }
  }

  function toWorld(clientX: number, clientY: number) {
    const r = viewport!.getBoundingClientRect()
    return {
      x: (clientX - r.left - pan.x) / scale,
      y: (clientY - r.top - pan.y) / scale,
    }
  }

  function roleUnder(e: PointerEvent): string {
    const el = document.elementFromPoint(e.clientX, e.clientY)
    return (el?.closest('[data-role]') as HTMLElement | null)?.dataset.role ?? ''
  }

  function clampZoom(z: number) {
    return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, Math.round(z * 100) / 100))
  }

  export function fit() {
    if (!viewport || !members.length) return
    const r = viewport.getBoundingClientRect()
    if (!r.width || !r.height) return
    const gw = Math.max(NODE_W, bounds.maxX - bounds.minX) + PAD * 2
    const gh = Math.max(height, bounds.maxY - bounds.minY) + PAD * 2
    const next = clampZoom(Math.min(1.05, r.width / gw, r.height / gh))
    scale = next
    const cx = (bounds.minX + bounds.maxX) / 2
    const cy = (bounds.minY + bounds.maxY) / 2
    pan = { x: Math.round(r.width / 2 - cx * next), y: Math.round(r.height / 2 - cy * next) }
  }

  function zoomBy(delta: number) {
    if (!viewport) return
    const r = viewport.getBoundingClientRect()
    zoomAt(scale + delta, r.width / 2, r.height / 2)
  }

  function zoomAt(nextScale: number, vx: number, vy: number) {
    const clamped = clampZoom(nextScale)
    if (clamped === scale) return
    const wx = (vx - pan.x) / scale
    const wy = (vy - pan.y) / scale
    scale = clamped
    pan = { x: vx - wx * clamped, y: vy - wy * clamped }
  }

  function resetView() {
    scale = 1
    pan = { x: 0, y: 0 }
  }

  function onwheel(e: WheelEvent) {
    if (!e.ctrlKey && !e.metaKey) return
    e.preventDefault()
    const r = viewport!.getBoundingClientRect()
    const factor = e.deltaY < 0 ? 1.12 : 0.89
    zoomAt(scale * factor, e.clientX - r.left, e.clientY - r.top)
  }

  function onCanvasDown(e: PointerEvent) {
    if (e.button !== 0 && e.button !== 1) return
    if ((e.target as HTMLElement).closest('[data-role], .hud')) return
    panning = { px: e.clientX, py: e.clientY, ox: pan.x, oy: pan.y }
    viewport!.setPointerCapture(e.pointerId)
  }

  function onCanvasDblClick(e: MouseEvent) {
    if (!editable || !onaddat || members.length >= MAX_MEMBERS) return
    if ((e.target as HTMLElement).closest('[data-role], .hud')) return
    const w = toWorld(e.clientX, e.clientY)
    const snap = (v: number) => Math.max(12, Math.round(v / 8) * 8)
    onaddat(snap(w.x - NODE_W / 2), snap(w.y - height / 2))
  }

  function down(e: PointerEvent, m: Member) {
    if (e.button !== 0) return
    if ((e.target as HTMLElement).closest('input, select, textarea, a, [data-nodrag]')) return
    e.stopPropagation()
    drag = { role: m.role, px: e.clientX, py: e.clientY, x: m.x ?? 0, y: m.y ?? 0, moved: false }
    if (editable) (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  }

  function move(e: PointerEvent) {
    if (panning) {
      pan = { x: panning.ox + (e.clientX - panning.px), y: panning.oy + (e.clientY - panning.py) }
      return
    }
    if (link) {
      const p = toWorld(e.clientX, e.clientY)
      const over = roleUnder(e)
      const valid =
        !!over &&
        (link.dir === 'out' ? canReport(members, link.role, over) : canReport(members, over, link.role))
      link = { ...link, ...p, over: valid ? over : '' }
      return
    }
    if (!drag || !editable) return
    const dx = (e.clientX - drag.px) / scale
    const dy = (e.clientY - drag.py) / scale
    if (!drag.moved && Math.hypot(e.clientX - drag.px, e.clientY - drag.py) < 4) return
    drag.moved = true
    const snap = (v: number) => Math.max(12, Math.round(v / 8) * 8)
    onmove?.(drag.role, snap(drag.x + dx), snap(drag.y + dy))
  }

  function up() {
    if (panning) {
      panning = null
      return
    }
    if (link) {
      if (link.over) {
        if (link.dir === 'out') onconnect?.(link.role, link.over)
        else onconnect?.(link.over, link.role)
      }
      link = null
      return
    }
    if (drag && !drag.moved) onselect?.(drag.role)
    drag = null
  }

  function startLink(e: PointerEvent, m: Member, dir: 'out' | 'in') {
    e.stopPropagation()
    e.preventDefault()
    viewport!.setPointerCapture(e.pointerId)
    link = { dir, role: m.role, ...toWorld(e.clientX, e.clientY), over: '' }
  }

  function key(e: KeyboardEvent, m: Member) {
    if (e.key === 'Enter' || e.key === ' ') {
      if ((e.target as HTMLElement) !== e.currentTarget) return
      e.preventDefault()
      onselect?.(m.role)
    } else if (editable && (e.key === 'Delete' || e.key === 'Backspace') && m.role !== ORCHESTRATOR) {
      if ((e.target as HTMLElement).matches('input, textarea, select')) return
      e.preventDefault()
      onremove?.(m.role)
    }
  }

  let fittedOnce = false
  $effect(() => {
    void members.length
    if (!viewport || fittedOnce) return
    fittedOnce = true
    requestAnimationFrame(() => fit())
  })
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && expanded && (expanded = false)} />

{#if expanded}
  <div class="fs-scrim" role="presentation" onclick={() => (expanded = false)}></div>
{/if}
<div class="wrap" class:expanded>
  <div
    class="viewport"
    class:linking={!!link}
    class:panning={!!panning}
    bind:this={viewport}
    style:min-height="{expanded ? 0 : minHeight}px"
    role="group"
    aria-label={label}
    onwheel={onwheel}
    onpointerdown={onCanvasDown}
    onpointermove={move}
    onpointerup={up}
    onpointercancel={() => ((link = null), (drag = null), (panning = null))}
    ondblclick={onCanvasDblClick}
  >
    <div
      class="world"
      style:width="{canvasW}px"
      style:height="{canvasH}px"
      style:transform="translate({pan.x}px, {pan.y}px) scale({scale})"
    >
      <svg width={canvasW} height={canvasH} aria-hidden="true">
        <defs>
          <marker id="{uid}-arr-def" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
            <path class="arrow" d="M 1 2 L 8 5 L 1 8 z" />
          </marker>
          <marker id="{uid}-arr-work" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
            <path class="arrow working" d="M 1 2 L 8 5 L 1 8 z" />
          </marker>
          <marker id="{uid}-arr-ret" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
            <path class="arrow returning" d="M 1 2 L 8 5 L 1 8 z" />
          </marker>
          <marker id="{uid}-arr-appr" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
            <path class="arrow approval" d="M 1 2 L 8 5 L 1 8 z" />
          </marker>
        </defs>
        {#each edges as e (e.key)}
          <path
            id={e.id}
            class="edge"
            class:working={e.state === 'working'}
            class:returning={e.state === 'returning'}
            class:approval={e.state === 'approval' || e.state === 'needs_input'}
            marker-end={markerEnd(e.state)}
            d={e.d}
          />
          {#if e.state === 'working'}
            <circle class="packet working" r="3.6">
              <animateMotion dur="1.4s" repeatCount="indefinite" keyPoints="0;1" keyTimes="0;1" calcMode="linear">
                <mpath href="#{e.id}" />
              </animateMotion>
            </circle>
            <circle class="packet working" r="2.6" opacity="0.65">
              <animateMotion dur="1.4s" begin="0.7s" repeatCount="indefinite" keyPoints="0;1" keyTimes="0;1" calcMode="linear">
                <mpath href="#{e.id}" />
              </animateMotion>
            </circle>
          {:else if e.state === 'returning'}
            <circle class="packet returning" r="4">
              <animateMotion dur="1.1s" repeatCount="indefinite" keyPoints="1;0" keyTimes="0;1" calcMode="linear">
                <mpath href="#{e.id}" />
              </animateMotion>
            </circle>
          {:else if e.state === 'approval' || e.state === 'needs_input'}
            <circle class="packet approval" r="3.6">
              <animateMotion dur="1.8s" repeatCount="indefinite" keyPoints="0;0.55;0.55" keyTimes="0;0.6;1" calcMode="linear">
                <mpath href="#{e.id}" />
              </animateMotion>
            </circle>
          {/if}
        {/each}
        {#if link}
          {@const src = at(link.role)}
          {#if src}
            {@const sx = (src.x ?? 0) + NODE_W / 2}
            {@const sy = link.dir === 'out' ? (src.y ?? 0) + height : (src.y ?? 0)}
            <path class="edge new" d={`M${sx},${sy} L${link.x},${link.y}`} />
          {/if}
        {/if}
      </svg>

      {#each edges as e (e.key)}
        {#if e.state && e.label}
          <div
            class="epill {e.state}"
            style:left="{e.mx}px"
            style:top="{e.my}px"
            title={e.title}
          >
            <span class="epill-text">{e.label}</span>
            {#if e.count > 1}<span class="epill-cnt">×{e.count}</span>{/if}
          </div>
        {/if}
      {/each}

      {#each members as m (m.role)}
        {@const isTop = m.role === ORCHESTRATOR}
        {@const liveSt = nodeStates?.[m.role] ?? ''}
        <div
          class="node"
          class:top={isTop}
          class:sel={selected === m.role}
          class:target={link?.over === m.role}
          class:editable
          class:live-working={liveSt === 'working'}
          class:live-needs={liveSt === 'needs_input'}
          class:live-waiting={liveSt === 'waiting'}
          class:live-done={liveSt === 'done'}
          data-role={m.role}
          style:left="{m.x ?? 0}px"
          style:top="{m.y ?? 0}px"
          style:width="{NODE_W}px"
          style:height="{height}px"
          role="button"
          tabindex="0"
          aria-pressed={selected === m.role}
          onpointerdown={(e) => down(e, m)}
          onkeydown={(e) => key(e, m)}
        >
          {#if editable && !isTop}
            <button
              class="port top"
              data-nodrag
              title="Drag onto a lead to change who {m.role} reports to"
              aria-label="Change lead of {m.role}"
              onpointerdown={(e) => startLink(e, m, 'in')}
            ></button>
          {:else if !isTop}
            <span class="port-dot top" aria-hidden="true"></span>
          {/if}

          {@render node(m)}

          {#if editable}
            <div class="nacts" data-nodrag>
              {#if onaddchild && members.length < MAX_MEMBERS}
                <button
                  type="button"
                  class="nact"
                  title="Add a role under {m.role}"
                  aria-label="Add role under {m.role}"
                  onclick={(e) => (e.stopPropagation(), onaddchild(m.role))}
                >
                  <Icon name="plus" size={12} />
                </button>
              {/if}
              {#if !isTop && onduplicate && members.length < MAX_MEMBERS}
                <button
                  type="button"
                  class="nact"
                  title="Duplicate {m.role}"
                  aria-label="Duplicate {m.role}"
                  onclick={(e) => (e.stopPropagation(), onduplicate(m.role))}
                >
                  <Icon name="copy" size={11} />
                </button>
              {/if}
              {#if !isTop && onremove}
                <button
                  type="button"
                  class="nact danger"
                  title="Remove {m.role}"
                  aria-label="Remove {m.role}"
                  onclick={(e) => (e.stopPropagation(), onremove(m.role))}
                >
                  <Icon name="x" size={12} />
                </button>
              {/if}
            </div>
            <button
              class="port bottom"
              data-nodrag
              title="Drag onto a role to make it report to {m.role}"
              aria-label="Make a role report to {m.role}"
              onpointerdown={(e) => startLink(e, m, 'out')}
            ></button>
          {/if}
        </div>
      {/each}
    </div>

    <div class="hud" data-nodrag>
      <button type="button" class="hbtn" title="Zoom out" onclick={() => zoomBy(-0.15)}><Icon name="minus" size={13} /></button>
      <button type="button" class="hbtn pct mono" title="Reset zoom (100%)" onclick={resetView}>{Math.round(scale * 100)}%</button>
      <button type="button" class="hbtn" title="Zoom in" onclick={() => zoomBy(0.15)}><Icon name="plus" size={13} /></button>
      <button type="button" class="hbtn" title="Fit chart to view" onclick={fit}>Fit</button>
      <button
        type="button"
        class="hbtn"
        title={expanded ? 'Exit fullscreen (Esc)' : 'Expand canvas'}
        onclick={() => {
          expanded = !expanded
          requestAnimationFrame(() => fit())
        }}
      >
        <Icon name={expanded ? 'x' : 'monitor'} size={13} />
      </button>
    </div>
  </div>
</div>

<style>
  .fs-scrim {
    position: fixed;
    inset: 0;
    z-index: 40;
    background: #26232255;
    backdrop-filter: blur(2px);
  }
  .wrap {
    position: relative;
  }
  .wrap.expanded {
    position: fixed;
    inset: 20px;
    z-index: 41;
    display: flex;
  }
  .viewport {
    position: relative;
    flex: 1;
    overflow: hidden;
    max-width: 100%;
    height: 100%;
    border: var(--stroke) solid var(--line);
    border-radius: 14px;
    background:
      radial-gradient(circle, var(--line) 1px, transparent 1.2px) 0 0 / 16px 16px,
      var(--bg);
    cursor: grab;
    touch-action: none;
  }
  .viewport.panning {
    cursor: grabbing;
  }
  .viewport.linking {
    cursor: crosshair;
  }
  .world {
    position: relative;
    transform-origin: 0 0;
  }
  svg {
    position: absolute;
    inset: 0;
    overflow: visible;
    pointer-events: none;
  }
  .edge {
    fill: none;
    stroke: var(--line-strong, var(--muted));
    stroke-width: 1.75;
    transition: stroke 0.2s;
  }
  .edge.new {
    stroke: var(--ink);
    stroke-dasharray: 5 4;
  }
  .edge.working {
    stroke: var(--blue);
    stroke-width: 2.3;
    stroke-dasharray: 6 4;
    animation: flow 0.7s linear infinite;
  }
  .edge.returning {
    stroke: var(--green, #2f855a);
    stroke-width: 2.3;
    stroke-dasharray: 6 4;
    animation: flow-rev 0.7s linear infinite;
  }
  .edge.approval {
    stroke: var(--amber);
    stroke-width: 2.2;
    stroke-dasharray: 4 4;
    animation: flow 1.1s linear infinite;
  }
  .arrow {
    fill: var(--line-strong, var(--muted));
  }
  .arrow.working {
    fill: var(--blue);
  }
  .arrow.returning {
    fill: var(--green, #2f855a);
  }
  .arrow.approval {
    fill: var(--amber);
  }
  .packet.working {
    fill: var(--blue);
    filter: drop-shadow(0 0 3px var(--blue));
  }
  .packet.returning {
    fill: var(--green, #2f855a);
    filter: drop-shadow(0 0 3px var(--green, #2f855a));
  }
  .packet.approval {
    fill: var(--amber);
    filter: drop-shadow(0 0 3px var(--amber));
  }
  @keyframes flow {
    from {
      stroke-dashoffset: 20;
    }
    to {
      stroke-dashoffset: 0;
    }
  }
  @keyframes flow-rev {
    from {
      stroke-dashoffset: 0;
    }
    to {
      stroke-dashoffset: 20;
    }
  }
  .epill {
    position: absolute;
    z-index: 3;
    transform: translate(-50%, -50%);
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-width: 158px;
    padding: 1px 7px;
    border-radius: 999px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    font-size: 10px;
    font-weight: 700;
    white-space: nowrap;
    box-shadow: 0 2px 6px #00000014;
    pointer-events: auto;
  }
  .epill-text {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .epill-cnt {
    padding: 0 4px;
    border-radius: 999px;
    background: color-mix(in srgb, currentColor 15%, transparent);
    font-size: 9.5px;
  }
  .epill.working {
    border-color: color-mix(in srgb, var(--blue) 55%, var(--line));
    color: var(--blue);
  }
  .epill.returning {
    border-color: color-mix(in srgb, var(--green, #2f855a) 55%, var(--line));
    color: var(--green, #2f855a);
  }
  .epill.approval,
  .epill.needs_input {
    border-color: color-mix(in srgb, var(--amber) 60%, var(--line));
    color: var(--amber);
  }
  .node {
    position: absolute;
    z-index: 2;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 2px;
    padding: 6px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
    cursor: pointer;
    user-select: none;
    transition: border-color 0.15s, box-shadow 0.15s;
  }
  .node.top {
    border-color: color-mix(in srgb, var(--ink) 45%, var(--line));
  }
  .node.live-working {
    border-color: var(--blue);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--blue) 22%, transparent);
    animation: pulse-work 2.2s ease-in-out infinite;
  }
  .node.live-waiting {
    border-style: dashed;
    border-color: color-mix(in srgb, var(--blue) 55%, var(--line));
  }
  .node.live-needs {
    border-color: var(--amber);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--amber) 28%, transparent);
  }
  .node.live-done {
    border-color: var(--green, #2f855a);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--green, #2f855a) 22%, transparent);
  }
  @keyframes pulse-work {
    0%,
    100% {
      box-shadow: 0 0 0 1.5px color-mix(in srgb, var(--blue) 18%, transparent);
    }
    50% {
      box-shadow: 0 0 0 3.5px color-mix(in srgb, var(--blue) 32%, transparent);
    }
  }
  .node.editable {
    cursor: grab;
  }
  .node.sel {
    border-color: var(--ink);
    box-shadow: 0 0 0 1.5px var(--ink);
  }
  .node.target {
    border-color: var(--blue);
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--blue) 30%, transparent);
    background: var(--bg-hover);
  }
  .node:focus-visible {
    outline: 2px solid var(--ink);
    outline-offset: 2px;
  }
  .port {
    position: absolute;
    left: 50%;
    width: 12px;
    height: 12px;
    margin-left: -6px;
    padding: 0;
    border: var(--stroke) solid var(--ink);
    border-radius: 50%;
    background: var(--bg-raise);
    cursor: crosshair;
    transition: transform 0.1s, background 0.1s;
  }
  .port.top {
    top: -7px;
  }
  .port.bottom {
    bottom: -7px;
  }
  .port:hover {
    background: var(--ink);
    transform: scale(1.2);
  }
  .port-dot.top {
    position: absolute;
    left: 50%;
    top: -4px;
    width: 6px;
    height: 6px;
    margin-left: -3px;
    border-radius: 50%;
    background: var(--line-strong, var(--muted));
  }
  .nacts {
    position: absolute;
    top: -11px;
    right: 6px;
    display: flex;
    gap: 2px;
    padding: 1px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--bg-raise);
    opacity: 0;
    transition: opacity 0.12s;
  }
  .node:hover .nacts,
  .node.sel .nacts,
  .node:focus-within .nacts {
    opacity: 1;
  }
  .nact {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg-soft);
    cursor: pointer;
  }
  .nact:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .nact.danger:hover {
    color: var(--red);
  }
  .hud {
    position: absolute;
    top: 8px;
    right: 8px;
    z-index: 5;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding: 3px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: color-mix(in srgb, var(--bg-raise) 92%, transparent);
    backdrop-filter: blur(4px);
  }
  .hbtn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    height: 24px;
    min-width: 24px;
    padding: 0 6px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--fg-soft);
    font-size: 11.5px;
    font-weight: 700;
    cursor: pointer;
  }
  .hbtn:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .hbtn.pct {
    min-width: 42px;
    font-size: 11px;
  }
</style>
