<script lang="ts">
  import type { Snippet } from 'svelte'
  import { NODE_H, NODE_W, canReport, leadOf } from '../team'
  import type { Member } from '../types'

  // A team's org chart as a graph (ADR 0025): one card per role at its x/y,
  // a line from each lead down to its reports. Editable, a card drags to a
  // new place and the dot under it drags onto another card to make that one
  // report to it. Plain SVG and HTML, no library.
  let {
    members,
    selected = '',
    editable = false,
    height = NODE_H,
    label = 'Team chart',
    onselect,
    onmove,
    onconnect,
    node,
  }: {
    members: Member[]
    selected?: string
    editable?: boolean
    height?: number
    label?: string
    onselect?: (role: string) => void
    onmove?: (role: string, x: number, y: number) => void
    onconnect?: (lead: string, report: string) => void
    node: Snippet<[Member]>
  } = $props()

  const PAD = 12
  let canvas = $state<HTMLDivElement>()
  let link = $state<{ from: string; x: number; y: number; over: string } | null>(null)
  let drag: { role: string; px: number; py: number; x: number; y: number; moved: boolean } | null = null

  const at = (role: string) => members.find((m) => m.role === role)
  const width = $derived(Math.max(...members.map((m) => (m.x ?? 0) + NODE_W)) + PAD)
  const tall = $derived(Math.max(...members.map((m) => (m.y ?? 0) + height)) + PAD + (editable ? 14 : 0))
  const edges = $derived(
    members.flatMap((m) => {
      const lead = at(leadOf(m))
      return lead ? [{ key: `${lead.role}>${m.role}`, d: curve(lead, m) }] : []
    }),
  )

  function curve(a: Member, b: Member) {
    const x1 = (a.x ?? 0) + NODE_W / 2
    const y1 = (a.y ?? 0) + height
    const x2 = (b.x ?? 0) + NODE_W / 2
    const y2 = b.y ?? 0
    const my = (y1 + y2) / 2
    return `M${x1},${y1} C${x1},${my} ${x2},${my} ${x2},${y2}`
  }

  function point(e: PointerEvent) {
    const r = canvas!.getBoundingClientRect()
    return { x: e.clientX - r.left, y: e.clientY - r.top }
  }

  function roleUnder(e: PointerEvent): string {
    const el = document.elementFromPoint(e.clientX, e.clientY)
    return (el?.closest('[data-role]') as HTMLElement | null)?.dataset.role ?? ''
  }

  function down(e: PointerEvent, m: Member) {
    if (e.button !== 0) return
    if ((e.target as HTMLElement).closest('input, select, textarea, a, [data-nodrag]')) return
    drag = { role: m.role, px: e.clientX, py: e.clientY, x: m.x ?? 0, y: m.y ?? 0, moved: false }
    if (editable) (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  }

  function move(e: PointerEvent) {
    if (link) {
      const p = point(e)
      const over = roleUnder(e)
      link = { ...link, ...p, over: over && canReport(members, link.from, over) ? over : '' }
      return
    }
    if (!drag || !editable) return
    const dx = e.clientX - drag.px
    const dy = e.clientY - drag.py
    if (!drag.moved && Math.hypot(dx, dy) < 4) return
    drag.moved = true
    const snap = (v: number) => Math.max(PAD, Math.round(v / 4) * 4)
    onmove?.(drag.role, snap(drag.x + dx), snap(drag.y + dy))
  }

  function up(e: PointerEvent) {
    if (link) {
      if (link.over) onconnect?.(link.from, link.over)
      link = null
      return
    }
    if (drag && !drag.moved) onselect?.(drag.role)
    drag = null
  }

  function startLink(e: PointerEvent, m: Member) {
    e.stopPropagation()
    e.preventDefault()
    canvas!.setPointerCapture(e.pointerId)
    link = { from: m.role, ...point(e), over: '' }
  }

  function key(e: KeyboardEvent, m: Member) {
    if (e.key === 'Enter' || e.key === ' ') {
      if ((e.target as HTMLElement) !== e.currentTarget) return
      e.preventDefault()
      onselect?.(m.role)
    }
  }
</script>

<div class="scroll">
  <div
    class="canvas"
    class:linking={!!link}
    bind:this={canvas}
    style:width="{width}px"
    style:height="{tall}px"
    role="group"
    aria-label={label}
    onpointermove={move}
    onpointerup={up}
    onpointercancel={() => ((link = null), (drag = null))}
  >
    <svg width={width} height={tall} aria-hidden="true">
      {#each edges as e (e.key)}<path d={e.d} />{/each}
      {#if link}
        {@const from = at(link.from)}
        {#if from}
          <path class="new" d={`M${(from.x ?? 0) + NODE_W / 2},${(from.y ?? 0) + height} L${link.x},${link.y}`} />
        {/if}
      {/if}
    </svg>
    {#each members as m (m.role)}
      <div
        class="node"
        class:sel={selected === m.role}
        class:target={link?.over === m.role}
        class:editable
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
        {@render node(m)}
        {#if editable}
          <button
            class="handle"
            data-nodrag
            title="Drag onto a role to make it report to {m.role}"
            aria-label="Make a role report to {m.role}"
            onpointerdown={(e) => startLink(e, m)}
          ></button>
        {/if}
      </div>
    {/each}
  </div>
</div>

<style>
  .scroll {
    overflow: auto;
    max-width: 100%;
    border: var(--stroke) solid var(--line);
    border-radius: 14px;
    background:
      radial-gradient(circle, var(--line) 1px, transparent 1.2px) 0 0 / 16px 16px,
      var(--bg);
  }
  .canvas {
    position: relative;
    min-width: 100%;
    touch-action: none;
  }
  .canvas.linking {
    cursor: crosshair;
  }
  svg {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }
  path {
    fill: none;
    stroke: var(--line-strong, var(--muted));
    stroke-width: 1.6;
  }
  path.new {
    stroke: var(--ink);
    stroke-dasharray: 4 4;
  }
  .node {
    position: absolute;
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
  }
  .node.editable {
    cursor: grab;
  }
  .node.sel {
    border-color: var(--ink);
    box-shadow: 0 0 0 1px var(--ink);
  }
  .node.target {
    border-color: var(--ink);
    background: var(--bg-hover);
  }
  .node:focus-visible {
    outline: 2px solid var(--ink);
    outline-offset: 2px;
  }
  .handle {
    position: absolute;
    left: 50%;
    bottom: -7px;
    width: 12px;
    height: 12px;
    margin-left: -6px;
    padding: 0;
    border: var(--stroke) solid var(--ink);
    border-radius: 50%;
    background: var(--bg-raise);
    cursor: crosshair;
  }
  .handle:hover {
    background: var(--ink);
  }
</style>
