<script lang="ts">
  import type { Mood } from '../mood'

  // The tofu cat (DESIGN §13.0). Each mood is the user's own drawing
  // (docs/brand/expressions, cut into web/public/cats); where the eyes are
  // round dots they were taken out of the picture and are drawn here as SVG
  // ellipses fitted to the same pixels, so they can blink and follow the
  // pointer. The rest of the life is whole-body: breathing, a squash on a new
  // mood, a bounce, a hop. Walking and running play the user's six-frame
  // cycles (docs/brand/cycles.png).
  let { mood, size = 120 }: { mood: Mood; size?: number } = $props()

  type Eye = { cx: number; cy: number; rx: number; ry: number; rot: number }
  // Measured on the 512 px drawings (darkness-weighted centre and spread).
  const EYES: Partial<Record<Mood, Eye[]>> = {
    loaf: [
      { cx: 100.7, cy: 282.4, rx: 10.4, ry: 14.4, rot: -3.2 },
      { cx: 192.1, cy: 313.0, rx: 10.6, ry: 14.5, rot: -2.6 },
    ],
    stretch: [
      { cx: 102.7, cy: 324.0, rx: 9.9, ry: 13.7, rot: -13.8 },
      { cx: 192.6, cy: 328.2, rx: 10.4, ry: 14.3, rot: -13.7 },
    ],
    surprised: [
      { cx: 112.1, cy: 282.0, rx: 10.9, ry: 15.1, rot: -2.7 },
      { cx: 202.7, cy: 312.3, rx: 11.0, ry: 15.1, rot: -2.0 },
    ],
    wink: [{ cx: 112.5, cy: 282.6, rx: 10.6, ry: 14.4, rot: -2.1 }],
  }
  const cycles: Partial<Record<Mood, string>> = { walking: 'walk', running: 'run' }
  const cycle = $derived(cycles[mood])
  const eyes = $derived(EYES[mood] ?? [])
  // Each cat blinks on its own beat.
  const beat = (Math.random() * 4).toFixed(2)

  // Big cats follow the pointer with their eyes.
  let svg: SVGSVGElement | undefined = $state()
  let look = $state({ x: 0, y: 0 })
  function follow(e: PointerEvent) {
    if (!svg) return
    const r = svg.getBoundingClientRect()
    const dx = e.clientX - (r.left + r.width * 0.3)
    const dy = e.clientY - (r.top + r.height * 0.58)
    const d = Math.hypot(dx, dy) || 1
    const k = Math.min(1, d / 400)
    look = { x: (dx / d) * 4 * k, y: (dy / d) * 3 * k }
  }
  $effect(() => {
    if (size < 96 || eyes.length === 0) return
    window.addEventListener('pointermove', follow, { passive: true })
    return () => window.removeEventListener('pointermove', follow)
  })
</script>

{#key mood}
  {#if cycle}
    <span
      class="cat cycle {cycle}"
      style:width="{size}px"
      style:height="{size}px"
      style:background-image="url(/cats/{cycle}-cycle.webp)"
      aria-hidden="true"
    ></span>
  {:else}
    <svg
      bind:this={svg}
      class="cat {mood}"
      width={size}
      height={size}
      viewBox="0 0 512 512"
      style:--beat="{beat}s"
      aria-hidden="true"
    >
      <ellipse class="shadow" cx="258" cy="484" rx="168" ry="11" />
      <g class="pop">
        <g class="body">
          <image href="/cats/{mood}.webp" width="512" height="512" />
          {#if eyes.length}
            <g class="eyes" style:transform="translate({look.x}px, {look.y}px)">
              {#each eyes as e}
                <g class="eye">
                  <ellipse cx={e.cx} cy={e.cy} rx={e.rx} ry={e.ry} transform="rotate({e.rot} {e.cx} {e.cy})" />
                </g>
              {/each}
            </g>
          {/if}
        </g>
      </g>
      {#if mood === 'sleepy'}
        <g class="zz"><text x="300" y="70">z</text><text x="336" y="40">z</text></g>
      {/if}
    </svg>
  {/if}
{/key}

<style>
  .cat {
    flex: none;
    display: block;
    overflow: visible;
    user-select: none;
  }
  .eye ellipse {
    fill: #2f2e2e;
  }
  .shadow {
    fill: var(--ink);
    opacity: 0.07;
  }
  .zz text {
    font: 800 48px var(--font, sans-serif);
    fill: var(--ink);
    opacity: 0;
  }

  /* --- Life --- */
  .pop,
  .body,
  .eye,
  .shadow,
  .zz text {
    transform-box: fill-box;
    transform-origin: 50% 50%;
  }
  /* A new mood lands with a little squash. */
  .pop {
    transform-origin: 50% 100%;
    animation: pop 0.45s cubic-bezier(0.3, 1.6, 0.5, 1);
  }
  .body {
    transform-origin: 50% 100%;
    animation: breathe 3.6s ease-in-out infinite;
  }
  .eyes {
    transition: transform 0.12s ease-out;
  }
  .eye {
    animation: blink 4.6s ease-in-out var(--beat) infinite;
  }

  .happy .pop,
  .celebrate .pop {
    animation:
      pop 0.45s cubic-bezier(0.3, 1.6, 0.5, 1),
      bounce 1.4s ease-in-out 0.5s infinite;
  }
  .surprised .pop {
    animation: hop 0.5s ease-out;
  }
  .surprised .eye {
    animation: none;
  }
  .grumpy .pop {
    animation:
      pop 0.45s cubic-bezier(0.3, 1.6, 0.5, 1),
      huff 3.2s ease-in-out 0.6s infinite;
  }
  .sleepy .body,
  .loaf .body,
  .coffee .body {
    animation-duration: 5.5s;
  }
  .sleepy .zz text {
    animation: zz 3.2s ease-out infinite;
  }
  .sleepy .zz text + text {
    animation-delay: 1.6s;
  }
  .stretch .body {
    animation: stretch 2.6s ease-in-out infinite;
  }
  .coding .body,
  .gamer .body {
    animation: type-bob 1.5s ease-in-out infinite;
  }
  .thinking .body,
  .detective .body {
    animation: ponder 3.4s ease-in-out infinite;
  }
  .reading .body,
  .night .body,
  .shield .body {
    animation-duration: 5.2s;
  }
  .conductor .pop,
  .teacher .pop {
    animation:
      pop 0.45s cubic-bezier(0.3, 1.6, 0.5, 1),
      conduct 2.2s ease-in-out 0.5s infinite;
  }
  .secret .pop {
    animation:
      pop 0.45s cubic-bezier(0.3, 1.6, 0.5, 1),
      cool-lean 4.2s ease-in-out 0.6s infinite;
  }

  /* Walking and running: the user's six frames side by side. */
  .cycle {
    background-repeat: no-repeat;
    background-size: 600% 100%;
  }
  .walk {
    animation:
      appear 0.35s ease-out,
      frames 0.96s steps(6) infinite;
  }
  .run {
    animation:
      appear 0.35s ease-out,
      frames 0.54s steps(6) infinite;
  }

  @keyframes appear {
    from {
      opacity: 0;
      transform: translateY(4px);
    }
  }
  /* Six frames: 0 %, 20 % … 100 %. */
  @keyframes frames {
    to {
      background-position-x: 120%;
    }
  }
  @keyframes pop {
    0% {
      transform: scale(1.06, 0.9);
    }
    60% {
      transform: scale(0.97, 1.04);
    }
  }
  @keyframes breathe {
    50% {
      transform: scale(1.012, 0.982);
    }
  }
  @keyframes blink {
    0%,
    93%,
    100% {
      scale: 1 1;
    }
    95% {
      scale: 1 0.1;
    }
  }
  @keyframes bounce {
    0%,
    100% {
      transform: translateY(0);
    }
    30% {
      transform: translateY(-14px) scale(0.98, 1.03);
    }
    55% {
      transform: translateY(0) scale(1.03, 0.97);
    }
  }
  @keyframes hop {
    0% {
      transform: scale(1.06, 0.9);
    }
    40% {
      transform: translateY(-30px) scale(0.96, 1.05);
    }
    75% {
      transform: translateY(0) scale(1.04, 0.95);
    }
  }
  /* A grumpy little shake now and then. */
  @keyframes huff {
    0%,
    80%,
    100% {
      transform: rotate(0);
    }
    84% {
      transform: rotate(-2.5deg);
    }
    88% {
      transform: rotate(2.5deg);
    }
    92% {
      transform: rotate(-1.5deg);
    }
  }
  @keyframes zz {
    0% {
      opacity: 0;
      transform: translate(0, 18px);
    }
    30% {
      opacity: 0.7;
    }
    100% {
      opacity: 0;
      transform: translate(26px, -34px);
    }
  }
  @keyframes stretch {
    0%,
    100% {
      transform: scale(1, 1);
    }
    45%,
    60% {
      transform: scale(1.06, 0.93);
    }
  }
  @keyframes type-bob {
    0%,
    100% {
      transform: translateY(0) scale(1, 1);
    }
    25% {
      transform: translateY(2px) scale(1.012, 0.988);
    }
    50% {
      transform: translateY(0) scale(1, 1);
    }
    75% {
      transform: translateY(2px) scale(1.01, 0.99);
    }
  }
  @keyframes ponder {
    0%,
    100% {
      transform: rotate(0deg) translateY(0);
    }
    45% {
      transform: rotate(-2.2deg) translateY(-3px);
    }
  }
  @keyframes conduct {
    0%,
    100% {
      transform: rotate(0deg) translateY(0);
    }
    30% {
      transform: rotate(-2.5deg) translateY(-6px);
    }
    70% {
      transform: rotate(2deg) translateY(-3px);
    }
  }
  @keyframes cool-lean {
    0%,
    75%,
    100% {
      transform: rotate(0deg);
    }
    85% {
      transform: rotate(-2deg) translateY(-2px);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .cat,
    .cat * {
      animation: none !important;
    }
  }
</style>
