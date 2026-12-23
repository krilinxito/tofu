<script lang="ts">
  import { onMount } from 'svelte'
  import { buildLoungeCats, nextRoamSpot, type LoungeCat, type SessionSource } from '../lounge'
  import type { Mood } from '../mood'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // Tofu Cat Lounge — cozy Herdr-inspired living room where every live agent is
  // a real Tofu cat resting, coding, directing, or calling for your attention.
  let {
    sources = [],
    night = false,
    singleSession = false,
    compact = false,
    emptyMood = 'loaf',
    emptyLine = 'All quiet in the studio',
    previewKinds = [],
    onselect,
    ontogglenight,
  }: {
    sources?: SessionSource[]
    night?: boolean
    singleSession?: boolean
    compact?: boolean
    emptyMood?: Mood
    emptyLine?: string
    /** Optional preview roles (e.g. from Home squad picker) shown when no cats are live yet. */
    previewKinds?: { kind: string; role: string }[]
    onselect?: (device: string, sessionId: string, agentId?: string) => void
    ontogglenight?: () => void
  } = $props()

  const cats = $derived(buildLoungeCats(sources, { night, singleSession }))
  const liveCount = $derived(cats.length)
  const workingCount = $derived(cats.filter((c) => c.tone === 'work').length)
  const askCount = $derived(cats.filter((c) => c.urgent).length)

  // Lightweight gentle patrolling for active coding cats (Herdr-style wandering).
  let tick = $state(0)
  let positions = $state<Record<string, { x: number; y: number; walking: boolean; flip: boolean }>>({})

  onMount(() => {
    const prefersReduced = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
    if (prefersReduced) return
    const timer = window.setInterval(() => {
      tick += 1
      const next: Record<string, { x: number; y: number; walking: boolean; flip: boolean }> = { ...positions }
      for (const c of cats) {
        if (!c.roam) {
          delete next[c.id]
          continue
        }
        // Only move a subset on each beat so the room stays calm and natural.
        if ((tick + c.id.length) % 2 !== 0) continue
        const prev = next[c.id] ?? { x: c.x, y: c.y, walking: false, flip: false }
        const dest = nextRoamSpot(c, tick)
        const dx = dest.x - prev.x
        next[c.id] = { x: dest.x, y: dest.y, walking: Math.abs(dx) > 1.5, flip: dx > 0 }
        // Settle back into coding/working pose once the 2.4s walk lands.
        const id = c.id
        window.setTimeout(() => {
          const cur = positions[id]
          if (cur?.walking) positions = { ...positions, [id]: { ...cur, walking: false } }
        }, 2300)
      }
      positions = next
    }, 5200)
    return () => clearInterval(timer)
  })

  function posOf(c: LoungeCat) {
    return positions[c.id] ?? { x: c.x, y: c.y, walking: false, flip: false }
  }
</script>

<section
  class="lounge"
  class:night
  class:compact
  aria-label="Tofu Cat Lounge"
>
  <div class="scene" aria-hidden="true">
    <img class="bg day" src="/lounge/day.webp" alt="" />
    <img class="bg night-img" src="/lounge/night.webp" alt="" />
    <div class="vignette"></div>
  </div>

  <div class="hud">
    <span class="status-pill">
      <span class="dot" class:live={workingCount > 0} class:ask={askCount > 0}></span>
      {#if liveCount === 0}
        {emptyLine}
      {:else if askCount > 0}
        {askCount} {askCount === 1 ? 'cat needs' : 'cats need'} you · {liveCount} in studio
      {:else if workingCount > 0}
        {workingCount} working · {liveCount} {liveCount === 1 ? 'cat' : 'cats'} in studio
      {:else}
        {liveCount} {liveCount === 1 ? 'cat resting' : 'cats resting'}
      {/if}
    </span>
    {#if ontogglenight}
      <button
        type="button"
        class="scene-btn"
        title={night ? 'Switch to Co-Pilot (Day)' : 'Switch to Factory (Night)'}
        onclick={ontogglenight}
      >
        <Icon name={night ? 'moon' : 'sun'} size={13} />
        <span>{night ? 'Night' : 'Day'}</span>
      </button>
    {/if}
  </div>

  <div class="floor">
    {#if cats.length > 0}
      {#each cats as c (c.id)}
        {@const p = posOf(c)}
        {@const catSize = compact ? 54 : cats.length > 5 ? 56 : 68}
        <button
          type="button"
          class="resident {c.tone}"
          class:urgent={c.urgent}
          class:walking={p.walking}
          style:left="{p.x}%"
          style:top="{p.y}%"
          style:z-index={Math.round(p.y)}
          title="{c.label}{c.sublabel ? ` · ${c.sublabel}` : ''} — {c.bubble}"
          onclick={() => onselect?.(c.device, c.sessionId, c.agentId)}
        >
          <span class="bubble {c.tone}">{c.bubble}</span>
          <span class="sprite" class:flip={p.flip}>
            <Cat mood={p.walking ? 'walking' : c.mood} size={catSize} />
          </span>
          <span class="tag">
            <AgentIcon kind={c.kind} size={11} />
            <span class="tname">{c.label}</span>
            {#if c.sublabel && !compact}<span class="tsub">{c.sublabel}</span>{/if}
          </span>
        </button>
      {/each}
    {:else if previewKinds.length > 1}
      {#each previewKinds.slice(0, 4) as pk, i (pk.role + i)}
        {@const xs = previewKinds.length === 2 ? [39, 61] : previewKinds.length === 3 ? [30, 50, 70] : [24, 41, 59, 76]}
        <div class="resident preview" style:left="{xs[i] ?? 50}%" style:top={i === 0 ? '70%' : '76%'}>
          <span class="sprite">
            <Cat mood={night ? 'night' : i === 0 ? 'conductor' : 'coding'} size={compact ? 54 : 68} />
          </span>
          <span class="tag">
            <AgentIcon kind={pk.kind} size={11} />
            <span class="tname">{pk.role}</span>
          </span>
        </div>
      {/each}
    {:else}
      <div class="resident preview solo-hero" style:left="50%" style:top="73%">
        <span class="sprite">
          <Cat mood={emptyMood} size={compact ? 64 : 84} />
        </span>
      </div>
    {/if}
  </div>
</section>

<style>
  .lounge {
    position: relative;
    width: 100%;
    height: 276px;
    border-radius: 18px;
    overflow: hidden;
    border: 1px solid var(--line);
    background: var(--bg-side);
    user-select: none;
    transition: border-color 0.35s ease;
  }
  .lounge.compact {
    height: 204px;
    border-radius: 14px;
  }
  .lounge.night {
    border-color: color-mix(in srgb, var(--amber) 32%, var(--line));
  }
  .scene {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }
  .bg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    object-position: center 42%;
    transition: opacity 0.55s ease;
  }
  .bg.night-img {
    opacity: 0;
  }
  .lounge.night .bg.night-img {
    opacity: 1;
  }
  /* Auto-match dark UI theme with a cozy warm dusk tint when in Day mode. */
  :global(:root[data-theme='dark']) .lounge:not(.night) .bg.day {
    filter: brightness(0.76) saturate(0.88) contrast(1.04);
  }
  @media (prefers-color-scheme: dark) {
    :global(:root:not([data-theme='light'])) .lounge:not(.night) .bg.day {
      filter: brightness(0.76) saturate(0.88) contrast(1.04);
    }
  }
  .vignette {
    position: absolute;
    inset: 0;
    background: linear-gradient(180deg, rgba(0, 0, 0, 0.05) 0%, transparent 28%, transparent 78%, rgba(0, 0, 0, 0.07) 100%);
  }

  .hud {
    position: absolute;
    top: 10px;
    left: 12px;
    right: 12px;
    z-index: 95;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    pointer-events: none;
  }
  .status-pill,
  .scene-btn {
    pointer-events: auto;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 10px;
    border-radius: 999px;
    font-size: 12px;
    font-weight: 700;
    backdrop-filter: blur(8px);
    -webkit-backdrop-filter: blur(8px);
    background: rgba(251, 248, 242, 0.84);
    color: #262322;
    border: 1px solid rgba(38, 35, 34, 0.12);
  }
  .lounge.night .status-pill,
  .lounge.night .scene-btn {
    background: rgba(28, 26, 24, 0.78);
    color: #f3ede3;
    border-color: rgba(243, 237, 227, 0.16);
  }
  .scene-btn {
    cursor: pointer;
    transition: transform 0.12s ease, background 0.15s ease;
  }
  .scene-btn:hover {
    transform: translateY(-1px);
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: #9b9288;
  }
  .dot.live {
    background: #5f9e66;
    box-shadow: 0 0 0 3px rgba(95, 158, 102, 0.26);
  }
  .dot.ask {
    background: #cf8d1c;
    box-shadow: 0 0 0 3px rgba(207, 141, 28, 0.3);
  }

  .floor {
    position: absolute;
    inset: 0;
  }
  .resident {
    position: absolute;
    transform: translate(-50%, -62%);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1px;
    border: 0;
    background: none;
    padding: 0;
    cursor: pointer;
    transition:
      left 2.3s ease-in-out,
      top 2.3s ease-in-out,
      transform 0.16s ease;
  }
  .resident:hover {
    transform: translate(-50%, -66%) scale(1.04);
    z-index: 98 !important;
  }
  .resident.preview {
    cursor: default;
    pointer-events: none;
  }
  .sprite {
    display: block;
    line-height: 0;
    filter: drop-shadow(0 3px 4px rgba(38, 35, 34, 0.16));
  }
  .lounge.night .sprite {
    filter: drop-shadow(0 4px 8px rgba(0, 0, 0, 0.48));
  }
  .sprite.flip {
    transform: scaleX(-1);
  }

  .bubble {
    font-size: 11px;
    font-weight: 750;
    line-height: 1.2;
    padding: 2px 8px;
    border-radius: 999px;
    white-space: nowrap;
    max-width: 148px;
    overflow: hidden;
    text-overflow: ellipsis;
    background: rgba(255, 254, 251, 0.92);
    color: #262322;
    border: 1px solid rgba(38, 35, 34, 0.14);
    box-shadow: 0 2px 6px rgba(38, 35, 34, 0.08);
    margin-bottom: -4px;
    z-index: 2;
  }
  .lounge.night .bubble {
    background: rgba(34, 32, 30, 0.9);
    color: #f3ede3;
    border-color: rgba(243, 237, 227, 0.18);
  }
  .bubble.ask {
    background: #cf8d1c;
    color: #fff;
    border-color: #b47812;
    animation: nudge 2.2s ease-in-out infinite;
  }
  .bubble.err {
    background: #c9564a;
    color: #fff;
    border-color: #a74338;
  }
  .bubble.done {
    background: #5f9e66;
    color: #fff;
    border-color: #4d8553;
  }
  .bubble.rest {
    opacity: 0.85;
  }

  .tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 7px;
    border-radius: 999px;
    font-size: 11px;
    font-weight: 750;
    background: rgba(251, 248, 242, 0.9);
    color: #262322;
    border: 1px solid rgba(38, 35, 34, 0.12);
    margin-top: -5px;
    max-width: 165px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .lounge.night .tag {
    background: rgba(28, 26, 24, 0.86);
    color: #f3ede3;
    border-color: rgba(243, 237, 227, 0.16);
  }
  .tsub {
    font-weight: 600;
    opacity: 0.65;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  @keyframes nudge {
    0%,
    100% {
      transform: translateY(0);
    }
    50% {
      transform: translateY(-3px);
    }
  }
  @media (max-width: 760px) {
    .lounge {
      height: 196px;
      border-radius: 14px;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .resident,
    .bubble.ask {
      transition: none;
      animation: none;
    }
  }
</style>
