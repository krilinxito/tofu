<script lang="ts">
  import type { Mood } from '../mood'

  // The tofu cat in one of its expressions (DESIGN §13.0). Walking and
  // running play the user's six-frame cycles (docs/brand/cycles.png).
  let { mood, size = 120 }: { mood: Mood; size?: number } = $props()

  const cycles: Partial<Record<Mood, string>> = { walking: 'walk', running: 'run' }
  const cycle = $derived(cycles[mood])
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
    <img class="cat {mood}" src="/cats/{mood}.webp" width={size} height={size} alt="" draggable="false" />
  {/if}
{/key}

<style>
  .cat {
    flex: none;
    display: block;
    user-select: none;
    animation: appear 0.35s ease-out;
  }
  .cycle {
    background-repeat: no-repeat;
    background-size: 600% 100%;
  }
  .walk {
    animation: appear 0.35s ease-out, frames 0.96s steps(6) infinite;
  }
  .run {
    animation: appear 0.35s ease-out, frames 0.54s steps(6) infinite;
  }
  .surprised {
    animation: hop 0.45s ease-out;
  }
  .sleepy,
  .loaf {
    animation: appear 0.35s ease-out, breathe 4s ease-in-out 0.35s infinite;
    transform-origin: 50% 100%;
  }
  @keyframes appear {
    from {
      opacity: 0;
      transform: translateY(4px);
    }
  }
  /* Six frames side by side: 0 %, 20 % … 100 %. */
  @keyframes frames {
    to {
      background-position-x: 120%;
    }
  }
  @keyframes hop {
    40% {
      transform: translateY(-10px);
    }
  }
  @keyframes breathe {
    50% {
      transform: scaleY(0.985);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .cat {
      animation: none !important;
    }
  }
</style>
