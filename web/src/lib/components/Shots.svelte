<script lang="ts">
  import type { Shot } from '../conversation'
  import type { Conversation } from '../reader.svelte'
  import Picture from './Picture.svelte'
  import Viewer from './Viewer.svelte'

  // Images in a row; a tap opens them at full size.
  let { conv, shots, big = false }: { conv: Conversation; shots: Shot[]; big?: boolean } = $props()

  const MAX = 6
  const shown = $derived(big || shots.length <= MAX ? shots : shots.slice(0, MAX - 1))
  let at = $state(-1)
</script>

<div class="shots" class:big>
  {#each shown as s, i (`${s.item}/${s.n}`)}
    <button title={s.title || 'Image'} onclick={() => (at = i)}><Picture {conv} shot={s} /></button>
  {/each}
  {#if shown.length < shots.length}
    <button class="more" title="More images" onclick={() => (at = shown.length)}>+{shots.length - shown.length}</button>
  {/if}
</div>
{#if at >= 0}<Viewer {conv} {shots} bind:at onclose={() => (at = -1)} />{/if}

<style>
  .shots {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  button {
    height: 104px;
    max-width: 210px;
    padding: 0;
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--bg-side);
    overflow: hidden;
    cursor: zoom-in;
  }
  .shots:not(.big) button :global(img) {
    width: auto;
    max-width: 208px;
    height: 102px;
    object-fit: cover;
  }
  .big {
    flex-direction: column;
    align-items: flex-start;
  }
  .big button {
    height: auto;
    max-width: 100%;
  }
  .more {
    width: 64px;
    font-weight: 700;
    color: var(--fg-soft);
  }
</style>
