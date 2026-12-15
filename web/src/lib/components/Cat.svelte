<script lang="ts">
  import type { Mood } from '../mood'

  // The tofu cat (DESIGN §13.0), drawn in parts from the user's artwork
  // (docs/brand) so that each part can move: it breathes, blinks, sways its
  // tail, twitches an ear, looks at the pointer when it is big enough, and
  // walks or runs on four short legs. Each mood is a set of parts.
  let { mood, size = 120 }: { mood: Mood; size?: number } = $props()

  const legs = $derived(mood === 'walking' || mood === 'running' || mood === 'stretch')
  const tailUp = $derived(legs || mood === 'happy')
  const eyes = $derived(mood === 'happy' ? 'smile' : mood === 'sleepy' ? 'closed' : mood === 'surprised' ? 'wide' : 'dot')
  // Each cat blinks on its own beat.
  const beat = (Math.random() * 4).toFixed(2)

  // Big cats follow the pointer with their eyes.
  let svg: SVGSVGElement | undefined = $state()
  let look = $state({ x: 0, y: 0 })
  function follow(e: PointerEvent) {
    if (!svg) return
    const r = svg.getBoundingClientRect()
    const dx = e.clientX - (r.left + r.width * 0.3)
    const dy = e.clientY - (r.top + r.height * 0.5)
    const d = Math.hypot(dx, dy) || 1
    const k = Math.min(1, d / 400)
    look = { x: (dx / d) * 3.2 * k, y: (dy / d) * 2.4 * k }
  }
  $effect(() => {
    if (size < 96 || eyes !== 'dot') return
    window.addEventListener('pointermove', follow, { passive: true })
    return () => window.removeEventListener('pointermove', follow)
  })
</script>

<svg
  bind:this={svg}
  class="cat {mood}"
  width={size}
  height={size}
  viewBox="0 18 262 262"
  style:--beat="{beat}s"
  style:--sw={size < 56 ? 8 : size < 110 ? 6 : 4.8}
  aria-hidden="true"
>
  <ellipse class="shadow" cx="128" cy="270" rx="98" ry="8" />
  {#key mood}
    <g class="pop">
      {#if legs}
        <g class="leg b1"><path d="M194 212 v26 a10 10 0 0 0 20 0 v-26" /><path class="toe" d="M201 245 v-5 M207 245 v-5" /></g>
        <g class="leg b2"><path d="M150 232 v24 a10 10 0 0 0 20 0 v-24" /><path class="toe" d="M157 263 v-5 M163 263 v-5" /></g>
        <g class="leg f2"><path d="M104 234 v26 a10 10 0 0 0 20 0 v-26" /><path class="toe" d="M111 267 v-5 M117 267 v-5" /></g>
        <g class="leg f1"><path d="M40 208 v26 a10 10 0 0 0 20 0 v-26" /><path class="toe" d="M47 241 v-5 M53 241 v-5" /></g>
      {/if}
      <!-- On its legs the body stands higher. -->
      <g transform={legs ? 'translate(0 -10)' : undefined}>
      <g class="body">
        {#if tailUp}
          <g class="tail"><path d="M222 160 C246 150 248 120 240 104 C237 97 244 90 251 97" /><path d="M222 160 C246 150 248 120 240 104 C237 97 244 90 251 97" /></g>
        {/if}
        <path class="top" d="M60 88 L119 33 Q123 29 128 31 L221 69 Q228 73 221 77 L134 108 L100 106 Z" />
        <path class="side" d="M134 108 L218 74 Q225 71 225 78 V216 Q225 223 218 226 L141 256 Q134 259 134 252 Z" />
        {#if !tailUp}
          <g class="tail"><path d="M192 234 C216 236 232 214 219 198 C209 188 194 196 202 210" /><path d="M192 234 C216 236 232 214 219 198 C209 188 194 196 202 210" /></g>
        {/if}
        <path class="front" d="M33 220 V100 Q33 94 38 93 L64 90 Q84 96 100 106 L134 108 V252 Q134 260 126 257 L41 227 Q33 224 33 220 Z" />
        <g class="ear left">
          <path class="earfill" d="M33 102 V96 L38 66 Q40 59 45 64 L66 90 L63 99 Z" />
          <path class="earin" d="M39 88 L42 72 L56 89 Z" />
          <path class="earline" d="M33 98 L38 66 Q40 59 45 64 L66 90" />
        </g>
        <g class="ear right">
          <path class="earfill" d="M101 113 L98 106 L118 84 Q122 79 125 85 L134 106 L131 114 Z" />
          <path class="earin" d="M108 104 L119 91 L121 105 Z" />
          <path class="earline" d="M98 106 L118 84 Q122 79 125 85 L134 110" />
        </g>
        <!-- The face is drawn flat and then laid on the front face's slant. -->
        <g class="face" transform="matrix(1 0.363 0 1 0 0)">
          <g class="blush"><ellipse cx="45" cy="152" rx="8" ry="4.5" /><ellipse cx="108" cy="152" rx="8" ry="4.5" /></g>
          {#if eyes === 'dot'}
            <g class="eyes blink" style:transform="translate({look.x}px, {look.y}px)">
              <ellipse cx="56" cy="138" rx="5" ry="6.4" />
              {#if mood === 'wink'}
                <path class="line" d="M91 140 q7 -9 14 0" />
              {:else}
                <ellipse cx="98" cy="138" rx="5" ry="6.4" />
              {/if}
            </g>
          {:else if eyes === 'wide'}
            <g class="eyes"><circle cx="56" cy="136" r="7.5" /><circle cx="98" cy="136" r="7.5" /><circle class="shine" cx="58.5" cy="133" r="2.5" /><circle class="shine" cx="100.5" cy="133" r="2.5" /></g>
          {:else if eyes === 'smile'}
            <g class="eyes"><path class="line" d="M48 141 q8 -11 16 0" /><path class="line" d="M90 141 q8 -11 16 0" /></g>
          {:else}
            <g class="eyes"><path class="line" d="M48 137 q8 8 16 0" /><path class="line" d="M90 137 q8 8 16 0" /></g>
          {/if}
          {#if mood === 'grumpy'}
            <path class="line" d="M45 124 L65 131 M109 124 L89 131" />
            <path class="line" d="M70 156 q7 -7 14 0" />
          {:else if mood === 'surprised'}
            <ellipse class="o" cx="77" cy="155" rx="4.4" ry="6" />
          {:else}
            <path class="line" d="M70 149 q3.5 6 7 0 q3.5 6 7 0" />
          {/if}
          <path class="line whisker" d="M24 144 l14 1 M25 151 l13 -2 M116 144 l14 -1 M116 151 l13 2" />
        </g>
        {#if mood === 'loaf'}
          <g class="paws">
            <ellipse cx="54" cy="229" rx="13" ry="8.5" transform="rotate(20 54 229)" />
            <ellipse cx="104" cy="247" rx="13" ry="8.5" transform="rotate(20 104 247)" />
            <path class="toe" d="M51 235 l2 -5 M58 238 l2 -5 M101 253 l2 -5 M108 256 l2 -5" />
          </g>
        {/if}
      </g>
      </g>
      {#if mood === 'sleepy'}
        <g class="zz"><text x="160" y="46">z</text><text x="182" y="28">z</text></g>
      {/if}
      {#if mood === 'running'}
        <g class="dust"><circle cx="236" cy="262" r="6" /><circle cx="252" cy="254" r="4" /></g>
      {/if}
    </g>
  {/key}
</svg>

<style>
  .cat {
    flex: none;
    display: block;
    overflow: visible;
    user-select: none;
    --cat-ink: #2b2725;
    --tofu: #fbf8f2;
    --tofu-top: #fffdf8;
    --tofu-side: #ece5da;
    --ear: #f1dcd3;
    --blush: #f3c9c0;
  }
  path,
  ellipse,
  circle {
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .front,
  .side,
  .top,
  .earline,
  .leg path,
  .paws ellipse {
    stroke: var(--cat-ink);
    stroke-width: var(--sw);
  }
  .front,
  .earfill,
  .paws ellipse,
  .leg path {
    fill: var(--tofu);
  }
  .earline {
    fill: none;
  }
  .cat .toe {
    fill: none;
    stroke-width: calc(var(--sw) * 0.5);
  }
  .top {
    fill: var(--tofu-top);
  }
  .side {
    fill: var(--tofu-side);
  }
  .earin {
    fill: var(--ear);
  }
  /* The tail is a white tube with an outline, like the artwork. */
  .tail path {
    fill: none;
    stroke: var(--cat-ink);
    stroke-width: calc(var(--sw) * 2.6);
  }
  .tail path + path {
    stroke: var(--tofu);
    stroke-width: calc(var(--sw) * 1.1);
  }
  .face ellipse,
  .face circle {
    fill: var(--cat-ink);
  }
  .face .shine {
    fill: #fff;
  }
  .face .blush ellipse {
    fill: var(--blush);
    opacity: 0.4;
  }
  .line {
    fill: none;
    stroke: var(--cat-ink);
    stroke-width: calc(var(--sw) * 0.8);
  }
  .whisker {
    stroke-width: calc(var(--sw) * 0.5);
  }
  .face .o {
    fill: var(--cat-ink);
  }
  .shadow {
    fill: var(--ink);
    opacity: 0.08;
  }
  .zz text {
    font: 800 26px var(--font, sans-serif);
    fill: var(--ink);
    opacity: 0;
  }
  .dust circle {
    fill: var(--ink);
    opacity: 0;
  }

  /* --- Life --- */
  .pop,
  .body,
  .tail,
  .ear,
  .leg,
  .eyes,
  .shadow,
  .zz text,
  .dust circle {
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
  .tail {
    transform-origin: 0% 100%;
    animation: sway 2.8s ease-in-out infinite;
  }
  .ear {
    transform-origin: 50% 100%;
  }
  .ear.right {
    animation: twitch 7s ease-in-out calc(var(--beat) * 1.7) infinite;
  }
  .blink {
    transform-origin: 50% 60%;
    animation: blink 4.6s ease-in-out var(--beat) infinite;
    transition: transform 0.12s ease-out;
  }
  .shadow {
    transform-origin: 50% 50%;
  }

  .happy .pop {
    animation: pop 0.45s cubic-bezier(0.3, 1.6, 0.5, 1), bounce 1.4s ease-in-out 0.5s infinite;
  }
  .happy .tail {
    animation-duration: 0.9s;
  }
  .surprised .pop {
    animation: hop 0.5s ease-out;
  }
  .surprised .ear {
    animation: perk 0.5s ease-out forwards;
  }
  .grumpy .ear.left {
    animation: flat 0.4s ease-out forwards;
  }
  .grumpy .ear.right {
    animation: flat-r 0.4s ease-out forwards;
  }
  .grumpy .tail {
    animation: flick 1.1s ease-in-out infinite;
  }
  .sleepy .body,
  .loaf .body {
    animation-duration: 5.5s;
  }
  .sleepy .tail,
  .loaf .tail {
    animation: none;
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

  /* Walking and running: legs in pairs, the body bobs. */
  .leg {
    transform-origin: 50% 0%;
  }
  .walking .leg {
    animation: step 0.8s ease-in-out infinite;
  }
  .walking .f2,
  .walking .b1 {
    animation-delay: -0.4s;
  }
  .walking .body {
    animation: bob 0.4s ease-in-out infinite;
  }
  .running .leg {
    animation: step 0.42s ease-in-out infinite;
  }
  .running .f2,
  .running .b2 {
    animation-delay: -0.21s;
  }
  .running .pop {
    animation: gallop 0.42s ease-in-out infinite;
  }
  .running .body {
    animation: lean 0.42s ease-in-out infinite;
    transform-origin: 30% 100%;
  }
  .running .tail {
    animation: sway 0.42s ease-in-out infinite;
  }
  .running .shadow {
    animation: shadow 0.42s ease-in-out infinite;
  }
  .running .dust circle {
    animation: dust 0.84s ease-out infinite;
  }
  .running .dust circle + circle {
    animation-delay: 0.2s;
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
  @keyframes sway {
    50% {
      transform: rotate(9deg);
    }
  }
  @keyframes flick {
    0%,
    60%,
    100% {
      transform: rotate(0);
    }
    70% {
      transform: rotate(14deg);
    }
    80% {
      transform: rotate(-6deg);
    }
  }
  @keyframes twitch {
    0%,
    90%,
    100% {
      transform: rotate(0);
    }
    93% {
      transform: rotate(-12deg);
    }
    96% {
      transform: rotate(4deg);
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
      transform: translateY(-7px) scale(0.98, 1.03);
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
      transform: translateY(-16px) scale(0.96, 1.05);
    }
    75% {
      transform: translateY(0) scale(1.04, 0.95);
    }
  }
  @keyframes perk {
    to {
      transform: scale(1.06, 1.16);
    }
  }
  @keyframes flat {
    to {
      transform: rotate(-24deg) scaleY(0.8);
    }
  }
  @keyframes flat-r {
    to {
      transform: rotate(22deg) scaleY(0.8);
    }
  }
  @keyframes zz {
    0% {
      opacity: 0;
      transform: translate(0, 10px);
    }
    30% {
      opacity: 0.7;
    }
    100% {
      opacity: 0;
      transform: translate(14px, -18px);
    }
  }
  @keyframes stretch {
    0%,
    100% {
      transform: scale(1, 1);
    }
    45%,
    60% {
      transform: scale(1.08, 0.9);
    }
  }
  @keyframes step {
    0%,
    100% {
      transform: rotate(16deg);
    }
    50% {
      transform: rotate(-16deg);
    }
  }
  @keyframes bob {
    50% {
      transform: translateY(-3px);
    }
  }
  @keyframes gallop {
    50% {
      transform: translateY(-10px);
    }
  }
  @keyframes lean {
    0%,
    100% {
      transform: rotate(-1.5deg) scale(1.03, 0.97);
    }
    50% {
      transform: rotate(1deg) scale(0.98, 1.02);
    }
  }
  @keyframes shadow {
    50% {
      transform: scale(0.8);
      opacity: 0.05;
    }
  }
  @keyframes dust {
    0% {
      opacity: 0.25;
      transform: translate(0, 0) scale(0.6);
    }
    100% {
      opacity: 0;
      transform: translate(18px, -6px) scale(1.4);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .cat * {
      animation: none !important;
    }
  }
</style>
