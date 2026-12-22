<script lang="ts">
  // A panel's edge that can be dragged to make it wider/narrower (axis='x') or
  // taller/shorter (axis='y'). It sits between the panel and its neighbour;
  // `panel` says on which side the panel is. Double-click (or Home) resets.
  import { clamp, widths } from '../widths.svelte'

  let {
    name,
    panel,
    axis = 'x',
    min = 180,
    max = 640,
  }: { name: string; panel: 'before' | 'after'; axis?: 'x' | 'y'; min?: number; max?: number } = $props()

  let el: HTMLDivElement
  let dragging = $state(false)
  let now = $state(0)

  const target = () => (panel === 'before' ? el.previousElementSibling : el.nextElementSibling) as HTMLElement | null
  // Never so large that the rest of the window has no room.
  const limit = () =>
    axis === 'y' ? Math.min(max, Math.max(min, window.innerHeight - 220)) : Math.min(max, Math.max(min, window.innerWidth - 320))

  function down(e: PointerEvent) {
    const t = target()
    if (!t || e.button !== 0) return
    e.preventDefault()
    el.setPointerCapture(e.pointerId)
    const rect = t.getBoundingClientRect()
    const start = axis === 'y' ? rect.height : rect.width
    const p0 = axis === 'y' ? e.clientY : e.clientX
    dragging = true
    const move = (m: PointerEvent) => {
      const dp = ((axis === 'y' ? m.clientY : m.clientX) - p0) * (panel === 'before' ? 1 : -1)
      now = clamp(start + dp, min, limit())
      widths.set(name, now)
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

  function key(e: KeyboardEvent) {
    const t = target()
    if (!t) return
    const grow = axis === 'y' ? (panel === 'before' ? 'ArrowDown' : 'ArrowUp') : panel === 'before' ? 'ArrowRight' : 'ArrowLeft'
    const shrink = axis === 'y' ? (panel === 'before' ? 'ArrowUp' : 'ArrowDown') : panel === 'before' ? 'ArrowLeft' : 'ArrowRight'
    const step = e.shiftKey ? 48 : 16
    const rect = t.getBoundingClientRect()
    const cur = axis === 'y' ? rect.height : rect.width
    if (e.key === grow) widths.set(name, (now = clamp(cur + step, min, limit())))
    else if (e.key === shrink) widths.set(name, (now = clamp(cur - step, min, limit())))
    else if (e.key === 'Home') widths.set(name, null)
    else return
    e.preventDefault()
  }
</script>

<!-- A focusable separator is the ARIA window splitter: it takes arrows, Home and drags. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  bind:this={el}
  class="resizer"
  class:y={axis === 'y'}
  class:dragging
  role="separator"
  aria-orientation={axis === 'y' ? 'horizontal' : 'vertical'}
  aria-label={axis === 'y' ? 'Drag to resize height; double-click to reset' : 'Drag to resize; double-click for the usual width'}
  aria-valuenow={now || undefined}
  aria-valuemin={min}
  aria-valuemax={max}
  tabindex="0"
  onpointerdown={down}
  ondblclick={() => widths.set(name, null)}
  onkeydown={key}
></div>

<style>
  .resizer {
    position: relative;
    flex: none;
    width: 0;
    z-index: 4;
    outline: none;
  }
  .resizer.y {
    width: auto;
    height: 0;
  }
  /* A wider grip than the line it shows. */
  .resizer::before {
    content: '';
    position: absolute;
    inset: 0 -5px;
    cursor: col-resize;
    touch-action: none;
  }
  .resizer.y::before {
    inset: -5px 0;
    cursor: row-resize;
  }
  .resizer::after {
    content: '';
    position: absolute;
    inset: 0 -1px;
    background: var(--ink);
    opacity: 0;
    transition: opacity 0.15s 0.1s;
    pointer-events: none;
  }
  .resizer.y::after {
    inset: -1px 0;
  }
  .resizer:hover::after,
  .resizer:focus-visible::after,
  .dragging::after {
    opacity: 0.35;
  }
  .dragging::after {
    opacity: 0.6;
    transition: none;
  }
  :global(body:has(.resizer:not(.y).dragging)) {
    cursor: col-resize;
    user-select: none;
  }
  :global(body:has(.resizer.y.dragging)) {
    cursor: row-resize;
    user-select: none;
  }
  :global(body:has(.resizer.dragging) iframe) {
    pointer-events: none;
  }
</style>
