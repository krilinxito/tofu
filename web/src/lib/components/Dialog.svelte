<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import Cat from './Cat.svelte'

  let value = $state('')
  let ok = $state<HTMLButtonElement>()
  let field = $state<HTMLInputElement>()

  // Each new question starts from its own text and takes the focus.
  $effect(() => {
    const c = dialog.current
    if (!c) return
    value = c.input ?? ''
    requestAnimationFrame(() => (c.input !== undefined ? field?.select() : ok?.focus()))
  })

  const yes = () => dialog.answer(dialog.current?.input !== undefined ? value.trim() : '')
  const no = () => dialog.answer(null)

  function onkey(e: KeyboardEvent) {
    if (!dialog.current) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      no()
    }
  }
</script>

<svelte:window onkeydowncapture={onkey} />

{#if dialog.current}
  {@const c = dialog.current}
  {#key c.id}
    <div class="scrim" role="presentation" onclick={no}></div>
    <div class="box surface" role="alertdialog" aria-modal="true" aria-labelledby="dialog-title">
      <div class="top">
        <Cat mood={c.mood ?? (c.danger ? 'surprised' : 'happy')} size={52} />
        <div class="words">
          <h2 id="dialog-title">{c.title}</h2>
          {#if c.body}<p class="muted">{c.body}</p>{/if}
        </div>
      </div>
      {#if c.input !== undefined}
        <!-- svelte-ignore a11y_autofocus -->
        <input
          class="field"
          bind:this={field}
          bind:value
          autofocus
          onkeydown={(e) => e.key === 'Enter' && value.trim() && yes()}
        />
      {/if}
      <div class="actions">
        <button class="btn" onclick={no}>{c.cancel ?? 'Cancel'}</button>
        <button
          class="btn primary"
          class:warn={c.danger}
          bind:this={ok}
          disabled={c.input !== undefined && !value.trim()}
          onclick={yes}>{c.ok ?? 'OK'}</button
        >
      </div>
    </div>
  {/key}
{/if}

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-dialog, 200);
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    animation: fade 0.15s ease-out;
  }
  .box {
    position: fixed;
    z-index: calc(var(--z-dialog, 200) + 1);
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    width: min(420px, calc(100vw - 32px));
    padding: 20px 20px 16px;
    border-radius: 22px;
    animation: pop 0.18s ease-out;
  }
  .top {
    display: flex;
    gap: 14px;
    align-items: flex-start;
  }
  .words {
    min-width: 0;
    padding-top: 4px;
  }
  h2 {
    margin: 0;
    font-size: 17px;
    font-weight: 800;
    line-height: 1.3;
  }
  p {
    margin: 6px 0 0;
    font-size: 14px;
    line-height: 1.45;
    white-space: pre-line;
    overflow-wrap: anywhere;
  }
  .field {
    width: 100%;
    margin-top: 14px;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 18px;
  }
  .btn.warn {
    background: var(--red);
    border-color: var(--red);
    color: #fff;
  }
  .btn.warn:hover {
    background: color-mix(in srgb, var(--red) 88%, #000);
  }
  @keyframes fade {
    from {
      opacity: 0;
    }
  }
  @keyframes pop {
    from {
      opacity: 0;
      transform: translate(-50%, -46%) scale(0.97);
    }
  }
  @media (max-width: 760px) {
    .box {
      top: auto;
      bottom: 0;
      transform: translateX(-50%);
      width: 100vw;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      padding-bottom: calc(16px + env(safe-area-inset-bottom));
      animation: none;
    }
  }
</style>
