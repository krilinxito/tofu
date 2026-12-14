<script lang="ts">
  import type { Shot } from '../conversation'
  import type { Conversation } from '../reader.svelte'
  import Icon from './Icon.svelte'

  // An image of the conversation, fetched when it comes into view.
  let { conv, shot }: { conv: Conversation; shot: Shot } = $props()

  let el: HTMLSpanElement | undefined = $state()
  let url = $state('')
  let failed = $state(false)

  $effect(() => {
    if (!el) return
    const io = new IntersectionObserver((seen) => {
      if (!seen.some((e) => e.isIntersecting)) return
      io.disconnect()
      conv.image(shot).then((u) => (url = u), () => (failed = true))
    })
    io.observe(el)
    return () => io.disconnect()
  })
</script>

<span class="picture" class:empty={!url} bind:this={el}>
  {#if url}<img src={url} alt={shot.title || 'Image'} />{:else if failed}<Icon name="image" size={18} />{/if}
</span>

<style>
  .picture {
    display: grid;
    place-items: center;
    min-width: 0;
    height: 100%;
    color: var(--muted);
  }
  .empty {
    min-width: 96px;
    min-height: 64px;
  }
  img {
    display: block;
    max-width: 100%;
    max-height: 100%;
    object-fit: contain;
  }
</style>
