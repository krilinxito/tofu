<script lang="ts">
  import { app } from '../state.svelte'
  import Cat from './Cat.svelte'
</script>

{#if app.toast}
  {#key app.toast.id}
    <div class="toast surface" role="status">
      <Cat mood={app.toast.mood} size={36} />
      <span>{app.toast.text}</span>
    </div>
  {/key}
{/if}

<style>
  .toast {
    position: fixed;
    z-index: var(--z-toast, 220);
    left: 50%;
    bottom: calc(24px + env(safe-area-inset-bottom));
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 16px 6px 8px;
    border-radius: 7px;
    border-bottom: 2px solid var(--ink);
    font-weight: 700;
    white-space: nowrap;
    animation: rise 0.25s ease-out;
  }
  @keyframes rise {
    from {
      opacity: 0;
      transform: translate(-50%, 8px);
    }
  }
</style>
