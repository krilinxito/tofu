<script lang="ts">
  import type { Mood } from '../mood'

  // The tofu cat in one of its expressions (DESIGN §13.0).
  let { mood, size = 120 }: { mood: Mood; size?: number } = $props()
</script>

{#key mood}
  <img class="cat {mood}" src="/cats/{mood}.webp" width={size} height={size} alt="" draggable="false" />
{/key}

<style>
  .cat {
    flex: none;
    display: block;
    user-select: none;
    animation: appear 0.35s ease-out;
  }
  .walking {
    animation: bob 0.9s ease-in-out infinite;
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
  @keyframes bob {
    50% {
      transform: translateY(-3px) rotate(-1.5deg);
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
