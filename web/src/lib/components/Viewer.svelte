<script lang="ts">
  import { onMount } from 'svelte'
  import type { Shot } from '../conversation'
  import type { Conversation } from '../reader.svelte'
  import Icon from './Icon.svelte'
  import Picture from './Picture.svelte'

  // Images at full size. Never mutates browser history on close so hash routes
  // and scroll position stay intact when dismissed via Esc or backdrop click.
  let { conv, shots, at = $bindable(), onclose }: { conv: Conversation; shots: Shot[]; at: number; onclose: () => void } = $props()

  let dialog: HTMLDialogElement
  const shot = $derived(shots[at] ?? shots[0])

  onMount(() => {
    if (!dialog.open) dialog.showModal()
    const closeOnNav = () => onclose()
    window.addEventListener('hashchange', closeOnNav)
    window.addEventListener('popstate', closeOnNav)
    return () => {
      window.removeEventListener('hashchange', closeOnNav)
      window.removeEventListener('popstate', closeOnNav)
      if (dialog?.open) dialog.close()
    }
  })
  const go = (by: number) => (at = Math.min(Math.max(at + by, 0), shots.length - 1))
  function onkeydown(e: KeyboardEvent) {
    e.stopPropagation()
    if (e.key === 'ArrowLeft') go(-1)
    if (e.key === 'ArrowRight') go(1)
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dialog} {onclose} {onkeydown} onclick={(e) => !(e.target as Element).closest('button, img') && onclose()}>
  <div class="bar">
    <span class="title">{shot.title}</span>
    {#if shots.length > 1}
      <span class="count">{at + 1} / {shots.length}</span>
      <button class="btn icon flip" title="Previous" disabled={!at} onclick={() => go(-1)}><Icon name="chevron-right" size={18} /></button>
      <button class="btn icon" title="Next" disabled={at === shots.length - 1} onclick={() => go(1)}><Icon name="chevron-right" size={18} /></button>
    {/if}
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" size={18} /></button>
  </div>
  <div class="stage">
    {#key `${shot.item}/${shot.n}`}<Picture {conv} {shot} />{/key}
  </div>
</dialog>

<style>
  dialog {
    width: 100vw;
    height: 100dvh;
    max-width: none;
    max-height: none;
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg);
  }
  dialog[open] {
    display: flex;
    flex-direction: column;
  }
  dialog::backdrop {
    background: var(--bg);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: none;
    padding: calc(8px + env(safe-area-inset-top)) 10px 8px 18px;
  }
  .title {
    flex: 1;
    min-width: 0;
    font-weight: 650;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .count {
    font-size: 12.5px;
    color: var(--muted);
  }
  .flip {
    transform: scaleX(-1);
  }
  .btn:disabled {
    opacity: 0.3;
    cursor: default;
  }
  .stage {
    flex: 1;
    min-height: 0;
    padding: 0 12px calc(16px + env(safe-area-inset-bottom));
  }
  .stage :global(.picture) {
    grid-template: minmax(0, 1fr) / minmax(0, 1fr);
  }
</style>
