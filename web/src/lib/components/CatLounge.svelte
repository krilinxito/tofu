<script lang="ts">
  import { onMount } from 'svelte'
  import { buildLoungeScene, loungeCanvasWidth, loungeSummary, nextRoamSpot, type LoungeCat, type LoungeEdge, type SessionSource } from '../lounge'
  import type { Mood } from '../mood'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // Tofu Cat Lounge — cozy Herdr-inspired living studio with REAL agent
  // hierarchy trees, animated lead→worker communication threads, and clean
  // multi-session zones on Home.
  let {
    sources = [],
    night = false,
    singleSession = false,
    compact = false,
    selectedAgentId = '',
    splitAgentId = '',
    emptyMood = 'loaf',
    emptyLine = 'All quiet in the studio',
    previewKinds = [],
    onselect,
    onapprove,
    ontogglenight,
    oneditrole,
    onaddcat,
  }: {
    sources?: SessionSource[]
    night?: boolean
    singleSession?: boolean
    compact?: boolean
    selectedAgentId?: string
    splitAgentId?: string
    emptyMood?: Mood
    emptyLine?: string
    /** Optional preview roles (e.g. from Home squad picker) shown when no cats are live yet. */
    previewKinds?: { kind: string; role: string }[]
    onselect?: (device: string, sessionId: string, agentId?: string) => void
    onapprove?: () => void
    ontogglenight?: () => void
    oneditrole?: (role: string) => void
    onaddcat?: () => void
  } = $props()

  // Optional session filter when 2+ live sessions are open on Home.
  let filterSession = $state('')
  let nowSec = $state(Math.floor(Date.now() / 1000))
  let boxEl: HTMLElement | undefined = $state()
  let boxW = $state(740)
  let boxH = $state(296)

  const liveSessions = $derived(
    sources.filter((src) => !src.session.ended_at && (src.session.team?.members?.length || src.session.agents.some((a) => a.state !== 'ended'))),
  )

  // Reset filter if the selected session ended.
  $effect(() => {
    if (filterSession && !liveSessions.some((src) => `${src.device}:${src.session.id}` === filterSession)) {
      filterSession = ''
    }
  })

  const scene = $derived(
    buildLoungeScene(sources, {
      night,
      singleSession,
      filterSessionId: singleSession ? '' : filterSession,
      nowSec,
    }),
  )
  const cats = $derived(scene.cats)
  const edges = $derived(scene.edges)
  const zones = $derived(scene.zones)
  const sum = $derived(loungeSummary(cats))
  const askCount = $derived(sum.asking)
  const workingCount = $derived(sum.working)
  // The rest of the sign, without the parts that are zero.
  const others = $derived(
    [askCount && sum.working && `${sum.working} working`, sum.idle && `${sum.idle} idle`, sum.absent && `${sum.absent} not started`, scene.hidden && `${scene.hidden} more ${scene.hidden === 1 ? 'session' : 'sessions'}`]
      .filter(Boolean)
      .join(' · '),
  )
  const deepTree = $derived(scene.maxDepth >= 2)
  const hasTree = $derived(edges.length > 0)
  const canvasW = $derived(loungeCanvasWidth(boxW, scene.maxRowCount))
  const scrollsX = $derived(canvasW > boxW + 2)

  // Gentle patrolling for standalone solo cats only (tree cats stay pinned to their edges).
  let tick = $state(0)
  let positions = $state<Record<string, { x: number; y: number; walking: boolean; flip: boolean }>>({})

  onMount(() => {
    let ro: ResizeObserver | undefined
    if (boxEl && typeof ResizeObserver !== 'undefined') {
      const updateSize = () => {
        if (!boxEl) return
        boxW = Math.max(200, Math.round(boxEl.clientWidth))
        boxH = Math.max(160, Math.round(boxEl.clientHeight))
      }
      updateSize()
      ro = new ResizeObserver(updateSize)
      ro.observe(boxEl)
    }

    const secTimer = window.setInterval(() => {
      nowSec = Math.floor(Date.now() / 1000)
    }, 3000)

    const prefersReduced = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
    let roamTimer = 0
    if (!prefersReduced) {
      roamTimer = window.setInterval(() => {
        tick += 1
        const next: Record<string, { x: number; y: number; walking: boolean; flip: boolean }> = { ...positions }
        for (const c of cats) {
          if (!c.roam) {
            delete next[c.id]
            continue
          }
          if ((tick + c.id.length) % 2 !== 0) continue
          const prev = next[c.id] ?? { x: c.x, y: c.y, walking: false, flip: false }
          const dest = nextRoamSpot(c, tick)
          const dx = dest.x - prev.x
          next[c.id] = { x: dest.x, y: dest.y, walking: Math.abs(dx) > 1.5, flip: dx > 0 }
          const id = c.id
          window.setTimeout(() => {
            const cur = positions[id]
            if (cur?.walking) positions = { ...positions, [id]: { ...cur, walking: false } }
          }, 2300)
        }
        positions = next
      }, 5200)
    }

    return () => {
      ro?.disconnect()
      clearInterval(secTimer)
      if (roamTimer) clearInterval(roamTimer)
    }
  })

  function posOf(c: LoungeCat) {
    return positions[c.id] ?? { x: c.x, y: c.y, walking: false, flip: false }
  }

  // Pixel-space smooth cubic Bezier curve between parent cat's tag and child cat's head.
  function edgePath(e: LoungeEdge) {
    const x1 = (e.fromX / 100) * canvasW
    const y1 = (e.fromY / 100) * boxH + (deepTree ? 26 : 30)
    const x2 = (e.toX / 100) * canvasW
    const y2 = (e.toY / 100) * boxH - (deepTree ? 30 : 34)
    const dy = Math.max(18, Math.abs(y2 - y1) * 0.5)
    const d = `M${x1.toFixed(1)},${y1.toFixed(1)} C${x1.toFixed(1)},${(y1 + dy).toFixed(1)} ${x2.toFixed(1)},${(y2 - dy).toFixed(1)} ${x2.toFixed(1)},${y2.toFixed(1)}`
    return { d }
  }

  function clickCat(c: LoungeCat) {
    if (c.standby && c.needsApproval && onapprove) {
      onapprove()
      return
    }
    if (!c.agentId && c.role && oneditrole) {
      oneditrole(c.role)
      return
    }
    onselect?.(c.device, c.sessionId, c.agentId)
  }

  const catSizeFor = (c: LoungeCat) => {
    if (deepTree) return compact ? 44 : 50
    if (hasTree) return compact ? 50 : cats.length > 5 ? 52 : 58
    return compact ? 54 : cats.length > 5 ? 56 : 68
  }
</script>

<section
  bind:this={boxEl}
  class="lounge"
  class:night
  class:compact
  class:has-tree={hasTree}
  class:deep-tree={deepTree}
  class:has-zones={zones.length > 1}
  aria-label="Tofu Cat Lounge"
>
  <div class="scene" aria-hidden="true">
    <img class="bg day" src="/lounge/day.webp" alt="" />
    <img class="bg night-img" src="/lounge/night.webp" alt="" />
    <div class="vignette"></div>
  </div>

  <!-- Top HUD: live status + multi-session filter pills + Day/Night toggle -->
  <div class="hud">
    <div class="hud-left">
      <span class="status-stamp" class:ask={askCount > 0} class:live={workingCount > 0 && askCount === 0}>
        <span class="stamp-mark" aria-hidden="true"></span>
        {#if cats.length === 0}
          {emptyLine}
        {:else if askCount > 0}
          <span>{askCount} {askCount === 1 ? 'needs' : 'need'} you</span>
          {#if others}<span class="stamp-sep">{others}</span>{/if}
        {:else if workingCount > 0}
          <span>{workingCount} working</span>
          {#if others}<span class="stamp-sep">{others}</span>{/if}
        {:else}
          <span>{others || 'Nobody working'}</span>
        {/if}
      </span>

      {#if !singleSession && liveSessions.length > 1}
        <div class="sess-filters" role="tablist" aria-label="Filter studio by session">
          <button
            type="button"
            class="sf"
            class:on={!filterSession}
            onclick={() => (filterSession = '')}
          >
            All ({liveSessions.length})
          </button>
          {#each liveSessions.slice(0, 4) as src (src.device + ':' + src.session.id)}
            {@const key = `${src.device}:${src.session.id}`}
            <button
              type="button"
              class="sf"
              class:on={filterSession === key}
              onclick={() => (filterSession = filterSession === key ? '' : key)}
            >
              {src.session.title || src.session.project}
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <div class="hud-right">
      {#if onaddcat}
        <button type="button" class="scene-btn" title="Add role / cat to squad" onclick={onaddcat}>
          <Icon name="plus" size={12} />
          <span>Add cat</span>
        </button>
      {/if}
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
  </div>

  <!-- Horizontal scroll stage guarantees >= 124px per cat even with 8-12 roles -->
  <div class="stage-scroll" class:scrolls-x={scrollsX}>
    <div class="stage" style:width="{canvasW}px">
      <!-- Multi-session floor dividers & clickable zone tags when 2+ sessions share the room -->
      {#if zones.length > 1}
        <div class="zones-layer" aria-hidden="true">
          {#each zones as z, i (z.id)}
            {#if i > 0}
              <span class="zone-divider" style:left="{(zones[i - 1].x2 + z.x1) / 2}%"></span>
            {/if}
            <button
              type="button"
              class="zone-pill"
              class:urgent={z.urgent}
              style:left="{z.cx}%"
              title="Open {z.title}"
              onclick={() => onselect?.(z.device, z.sessionId)}
            >
              {#if z.isTeam}<Icon name="network" size={10} />{/if}
              <span>{z.title}</span>
            </button>
          {/each}
        </div>
      {/if}

      <!-- Hierarchical graphite lines (Hobonichi pen style) with quiet matte ink markers -->
      {#if edges.length > 0}
        <svg class="threads" viewBox="0 0 {canvasW} {boxH}" aria-hidden="true">
          {#each edges as e (e.id)}
            {@const g = edgePath(e)}
            <path class="edge {e.state}" d={g.d}>
              {#if e.title}<title>{e.title}</title>{/if}
            </path>
            {#if e.state === 'working'}
              <circle class="packet work" r="2.8">
                <animateMotion dur="2.1s" repeatCount="indefinite" path={g.d} />
              </circle>
            {:else if e.state === 'returning'}
              <circle class="packet ret" r="2.8">
                <animateMotion dur="1.9s" repeatCount="indefinite" keyPoints="1;0" keyTimes="0;1" calcMode="linear" path={g.d} />
              </circle>
            {/if}
          {/each}
        </svg>
      {/if}

      <!-- Resident Tofu cats -->
      <div class="floor">
        {#if cats.length > 0}
          {#each cats as c (c.id)}
            {@const p = posOf(c)}
            {@const catSize = catSizeFor(c)}
            {@const isSelected = Boolean(selectedAgentId && c.agentId === selectedAgentId)}
            {@const isSplit = Boolean(splitAgentId && c.agentId === splitAgentId)}
            {@const showBubble = Boolean(c.bubble && (c.tone !== 'rest' || c.urgent || c.remoteDevice))}
            <button
              type="button"
              class="resident {c.tone}"
              class:urgent={c.urgent}
              class:selected={isSelected}
              class:in-split={isSplit}
              class:standby={c.standby && !c.urgent}
              class:walking={p.walking}
              style:left="{p.x}%"
              style:top="{p.y}%"
              style:z-index={isSelected ? Math.round(p.y) + 25 : isSplit ? Math.round(p.y) + 15 : Math.round(p.y)}
              aria-pressed={selectedAgentId ? isSelected : undefined}
              title="{c.label}{c.sublabel ? ` — ${c.sublabel}` : ''}{c.bubble ? `: ${c.bubble}` : c.standby ? ' (Standby — click to open role)' : ''}{oneditrole && c.role && c.agentId ? ' (Right-click or pencil to edit role)' : ''}"
              onclick={() => clickCat(c)}
              oncontextmenu={(e) => {
                if (oneditrole && c.role) {
                  e.preventDefault()
                  oneditrole(c.role)
                }
              }}
            >
              {#if showBubble}
                <span class="bubble {c.tone}">{c.bubble}</span>
              {/if}
              <span class="sprite" class:flip={p.flip}>
                <Cat mood={p.walking ? 'walking' : c.mood} size={catSize} />
              </span>
              <span class="tag-wrap">
                <span class="tag">
                  <AgentIcon kind={c.kind} size={13} />
                  <span class="tname">{c.label}</span>
                </span>
                {#if c.status}<span class="tstatus">{c.status}</span>{/if}
                {#if oneditrole && c.role}
                  <span
                    class="tag-edit"
                    role="button"
                    tabindex="0"
                    title="Edit role {c.role}"
                    aria-label="Edit role {c.role}"
                    onclick={(e) => {
                      e.stopPropagation()
                      oneditrole(c.role!)
                    }}
                    onkeydown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        e.stopPropagation()
                        oneditrole(c.role!)
                      }
                    }}
                  >
                    <Icon name="pencil" size={10} />
                  </span>
                {/if}
              </span>
            </button>
          {/each}
        {:else if previewKinds.length > 1}
          <!-- Preview hierarchy when no sessions are running yet -->
          <svg class="threads" viewBox="0 0 {canvasW} {boxH}" aria-hidden="true">
            {#each previewKinds.slice(1, 4) as _, idx (idx)}
              {@const n = Math.min(3, previewKinds.length - 1)}
              {@const cx = n === 1 ? 50 : n === 2 ? (idx === 0 ? 34 : 66) : 26 + idx * 24}
              {@const x1 = 0.5 * canvasW}
              {@const y1 = 0.44 * boxH + 22}
              {@const x2 = (cx / 100) * canvasW}
              {@const y2 = 0.78 * boxH - 26}
              {@const dy = Math.max(16, (y2 - y1) * 0.5)}
              <path class="edge idle" d="M{x1},{y1} C{x1},{y1 + dy} {x2},{y2 - dy} {x2},{y2}" />
            {/each}
          </svg>
          {#each previewKinds.slice(0, 4) as pk, i (pk.role + i)}
            {@const n = Math.min(3, previewKinds.length - 1)}
            {@const px = i === 0 ? 50 : n === 1 ? 50 : n === 2 ? (i === 1 ? 34 : 66) : 26 + (i - 1) * 24}
            {@const py = i === 0 ? 44 : 78}
            <div class="resident preview" style:left="{px}%" style:top="{py}%">
              <span class="sprite">
                <Cat mood={night ? 'night' : i === 0 ? 'conductor' : 'coding'} size={compact ? 50 : 58} />
              </span>
              <span class="tag">
                <AgentIcon kind={pk.kind} size={13} />
                <span class="tname">{pk.role}</span>
              </span>
            </div>
          {/each}
        {:else}
          <div class="resident preview solo-hero" style:left="50%" style:top="72%">
            <span class="sprite">
              <Cat mood={emptyMood} size={compact ? 64 : 84} />
            </span>
          </div>
        {/if}
      </div>
    </div>
  </div>
</section>

<style>
  .lounge {
    position: relative;
    isolation: isolate;
    z-index: 0;
    width: 100%;
    height: 276px;
    border-radius: 10px;
    overflow: hidden;
    border: 1px solid var(--line);
    background: var(--bg-side);
    user-select: none;
    transition: border-color 0.35s ease, height 0.25s ease;
  }
  .lounge.has-zones {
    height: 292px;
  }
  .lounge.has-tree {
    height: 344px;
  }
  .lounge.deep-tree {
    height: 416px;
  }
  .lounge.compact {
    height: 212px;
    border-radius: 8px;
  }
  .lounge.compact.has-tree {
    height: 256px;
  }
  .lounge.compact.deep-tree {
    height: 348px;
  }
  @media (max-height: 860px) {
    .lounge.compact {
      height: 172px;
    }
    .lounge.compact.has-tree {
      height: 200px;
    }
    .lounge.compact.deep-tree {
      height: 320px;
    }
  }
  .lounge.night {
    border-color: color-mix(in srgb, var(--blue) 38%, var(--line));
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
    background: linear-gradient(180deg, rgba(0, 0, 0, 0.05) 0%, transparent 28%, transparent 78%, rgba(0, 0, 0, 0.08) 100%);
  }

  /* HUD */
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
  .hud-left {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    min-width: 0;
  }
  .hud-right {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    pointer-events: auto;
  }
  .stage-scroll {
    position: absolute;
    inset: 0;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: thin;
    scrollbar-color: rgba(128, 122, 114, 0.35) transparent;
  }
  .stage-scroll:not(.scrolls-x) {
    overflow-x: hidden;
  }
  .stage-scroll::-webkit-scrollbar {
    height: 5px;
  }
  .stage-scroll::-webkit-scrollbar-track {
    background: transparent;
  }
  .stage-scroll::-webkit-scrollbar-thumb {
    background: rgba(128, 122, 114, 0.35);
    border-radius: 3px;
  }
  .stage {
    position: relative;
    min-width: 100%;
    height: 100%;
  }
  .stamp-sep {
    opacity: 0.68;
    font-weight: 600;
  }
  .tag-wrap {
    position: relative;
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    gap: 1px;
    margin-top: -5px;
  }
  .tag-edit {
    position: absolute;
    right: -10px;
    top: 11px;
    transform: translateY(-50%);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 18px;
    border-radius: 4px;
    border: 1px solid rgba(38, 35, 34, 0.16);
    background: rgba(255, 253, 250, 0.96);
    color: #5c554d;
    opacity: 0;
    pointer-events: none;
    transition: opacity 0.12s, color 0.12s, background 0.12s;
  }
  .lounge.night .tag-edit {
    background: rgba(24, 30, 44, 0.96);
    border-color: rgba(236, 232, 224, 0.2);
    color: #b8b5ae;
  }
  .resident:hover .tag-edit,
  .resident:focus-within .tag-edit,
  .tag-edit:focus-visible {
    opacity: 1;
    pointer-events: auto;
  }
  .tag-edit:hover {
    color: var(--fg);
    background: var(--bg-hover);
  }
  /* Hobonichi Fusen bookmark tabs */
  .status-stamp,
  .scene-btn {
    pointer-events: auto;
    --fold: #8c8378;
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 13px 0 9px;
    border-radius: 3px 0 3px 3px;
    font-size: 12px;
    font-weight: 700;
    backdrop-filter: blur(8px);
    -webkit-backdrop-filter: blur(8px);
    background: rgba(255, 253, 250, 0.94);
    color: #262322;
    border: 1px solid rgba(38, 35, 34, 0.16);
    border-bottom: 2px solid var(--fold);
    clip-path: polygon(0 0, calc(100% - 7px) 0, 100% 7px, 100% 100%, 0 100%);
  }
  .status-stamp::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    width: 7px;
    height: 7px;
    background: var(--fold);
    clip-path: polygon(0 0, 0 100%, 100% 100%);
    opacity: 0.85;
  }
  .status-stamp.live {
    --fold: #557e58;
  }
  .status-stamp.ask {
    --fold: #b84a39;
  }
  .scene-btn {
    border-radius: 5px;
    padding: 0 9px;
    border-bottom-width: 1px;
    clip-path: none;
    cursor: pointer;
    flex: none;
    transition: transform 0.12s ease;
  }
  .lounge.night .status-stamp,
  .lounge.night .scene-btn {
    --fold: #84848a;
    background: rgba(23, 24, 28, 0.9);
    color: #eceae5;
    border-color: rgba(236, 234, 229, 0.16);
  }
  .lounge.night .status-stamp.live {
    --fold: #82b086;
  }
  .lounge.night .status-stamp.ask {
    --fold: #da7868;
  }
  .stamp-mark {
    display: none;
  }
  .scene-btn:hover {
    transform: translateY(-1px);
  }
  .sess-filters {
    pointer-events: auto;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding: 2px;
    border-radius: 5px;
    background: rgba(255, 253, 250, 0.88);
    border: 1px solid rgba(38, 35, 34, 0.14);
    backdrop-filter: blur(8px);
  }
  .lounge.night .sess-filters {
    background: rgba(24, 30, 44, 0.84);
    border-color: rgba(236, 232, 224, 0.16);
  }
  .sf {
    height: 20px;
    padding: 0 8px;
    border: 0;
    border-radius: 3px;
    background: transparent;
    color: #5c554d;
    font-size: 11px;
    font-weight: 700;
    max-width: 112px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .lounge.night .sf {
    color: #b8b5ae;
  }
  .sf.on {
    background: #262322;
    color: #fbf8f2;
  }
  .lounge.night .sf.on {
    background: #eceae5;
    color: #171718;
  }

  /* Multi-session zone dividers & Hobonichi index tags */
  .zones-layer {
    position: absolute;
    inset: 0;
    z-index: 6;
    pointer-events: none;
  }
  .zone-divider {
    position: absolute;
    top: 30%;
    bottom: 14px;
    width: 0;
    border-left: 1px solid rgba(38, 35, 34, 0.12);
  }
  .lounge.night .zone-divider {
    border-left-color: rgba(236, 232, 224, 0.14);
  }
  .zone-pill {
    --fold: #8c8378;
    pointer-events: auto;
    position: absolute;
    bottom: 7px;
    transform: translateX(-50%);
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 22px;
    padding: 0 12px 0 8px;
    border-radius: 3px 0 3px 3px;
    border: 1px solid rgba(38, 35, 34, 0.16);
    border-bottom: 2px solid var(--fold);
    clip-path: polygon(0 0, calc(100% - 7px) 0, 100% 7px, 100% 100%, 0 100%);
    background: rgba(255, 253, 250, 0.94);
    color: #5c554d;
    font-size: 10.5px;
    font-weight: 700;
    white-space: nowrap;
    max-width: 164px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .zone-pill::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    width: 7px;
    height: 7px;
    background: var(--fold);
    clip-path: polygon(0 0, 0 100%, 100% 100%);
    opacity: 0.85;
  }
  .zone-pill:hover {
    color: #262322;
    border-color: #262322;
  }
  .lounge.night .zone-pill {
    --fold: #7fa6cb;
    background: rgba(23, 24, 28, 0.9);
    color: #b6b4ae;
    border-color: rgba(236, 234, 229, 0.16);
  }
  .zone-pill.urgent {
    --fold: #b84a39;
    color: #262322;
  }
  .lounge.night .zone-pill.urgent {
    --fold: #da7868;
    color: #eceae5;
  }

  /* Subtle continuous Hobonichi graphite lines — zero dashed arrows, zero neon glow */
  .threads {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    z-index: 12;
    pointer-events: none;
  }
  .edge {
    fill: none;
    stroke: rgba(38, 35, 34, 0.22);
    stroke-width: 1.15;
    stroke-linecap: round;
  }
  .lounge.night .edge {
    stroke: rgba(220, 230, 245, 0.24);
  }
  .edge.working {
    stroke: var(--blue);
    stroke-width: 1.5;
    opacity: 0.78;
  }
  .edge.returning {
    stroke: var(--green);
    stroke-width: 1.5;
    opacity: 0.8;
  }
  .edge.approval,
  .edge.needs_input {
    stroke: var(--red);
    stroke-width: 1.45;
    opacity: 0.75;
  }
  .packet.work {
    fill: var(--blue);
  }
  .packet.ret {
    fill: var(--green);
  }

  /* Cats */
  .floor {
    position: absolute;
    inset: 0;
  }
  .resident {
    position: absolute;
    transform: translate(-50%, -58%);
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
      transform 0.16s ease,
      opacity 0.2s ease;
  }
  .resident.standby {
    opacity: 0.78;
  }
  .resident.standby:hover {
    opacity: 1;
  }
  .resident:hover {
    transform: translate(-50%, -62%) scale(1.05);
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

  /* Origami folded-corner speech slips on cats */
  .bubble {
    --fold: #8c8378;
    position: relative;
    font-size: 10.5px;
    font-weight: 750;
    line-height: 1.25;
    padding: 2px 11px 2px 7px;
    border-radius: 3px 0 3px 3px;
    white-space: nowrap;
    max-width: 142px;
    overflow: hidden;
    text-overflow: ellipsis;
    background: rgba(255, 253, 248, 0.96);
    color: #262322;
    border: 1px solid rgba(38, 35, 34, 0.18);
    border-bottom: 2px solid var(--fold);
    clip-path: polygon(0 0, calc(100% - 7px) 0, 100% 7px, 100% 100%, 0 100%);
    margin-bottom: -2px;
    z-index: 2;
  }
  .bubble::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    width: 7px;
    height: 7px;
    background: var(--fold);
    clip-path: polygon(0 0, 0 100%, 100% 100%);
    opacity: 0.85;
  }
  .lounge.night .bubble {
    background: rgba(23, 24, 28, 0.94);
    color: #eceae5;
    border-color: rgba(236, 234, 229, 0.18);
  }
  .bubble.work {
    --fold: var(--blue);
  }
  .bubble.ask {
    --fold: var(--amber);
  }
  .bubble.err {
    --fold: var(--red);
  }
  .bubble.done {
    --fold: var(--green);
  }
  .bubble.rest {
    opacity: 0.88;
  }

  .tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 7px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 700;
    background: rgba(255, 253, 250, 0.95);
    color: #262322;
    border: 1px solid rgba(38, 35, 34, 0.15);
    max-width: 108px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tstatus {
    font-size: 10px;
    font-weight: 700;
    line-height: 1.2;
    padding: 0 5px;
    border-radius: 3px;
    white-space: nowrap;
    background: rgba(255, 253, 250, 0.86);
    color: #5c554d;
  }
  .lounge.night .tstatus {
    background: rgba(24, 30, 44, 0.86);
    color: #b8b5ae;
  }
  /* Whoever works moves; whoever rests doesn't. */
  .resident.work .sprite {
    animation: bob 1.5s ease-in-out infinite;
  }
  @keyframes bob {
    50% {
      translate: 0 -4px;
    }
  }
  .tname {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .resident.selected .tag {
    border-color: #262322;
    border-bottom: 2.5px solid #262322;
    background: #fffdfa;
    box-shadow: 0 2px 6px rgba(38, 35, 34, 0.18);
  }
  .resident.in-split .tag {
    border-bottom: 2.5px solid var(--blue);
  }
  .lounge.night .tag {
    background: rgba(24, 30, 44, 0.92);
    color: #ece8e0;
    border-color: rgba(236, 232, 224, 0.16);
  }
  .lounge.night .resident.selected .tag {
    border-color: #eceae5;
    border-bottom: 2.5px solid #eceae5;
    background: rgba(34, 42, 60, 0.98);
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.4);
  }

  @keyframes flow-down {
    to {
      stroke-dashoffset: -22;
    }
  }
  @keyframes flow-up {
    to {
      stroke-dashoffset: 22;
    }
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
      height: 228px;
      border-radius: 14px;
    }
    .lounge.has-tree {
      height: 268px;
    }
    .sess-filters {
      display: none;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .resident,
    .resident.work .sprite,
    .bubble.ask,
    .edge {
      transition: none;
      animation: none;
    }
  }
</style>
