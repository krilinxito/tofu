<script lang="ts">
  import { app } from '../state.svelte'
  import { homeMood } from '../mood'
  import { pairError, parseLink } from '../pairing'
  import Cat from './Cat.svelte'
  import { inApp, onPhone } from '../native'
  import ScanButton from './ScanButton.svelte'

  let link = $state('')
  let error = $state('')

  const m = $derived(homeMood({ devices: app.devices, live: app.sessions.live }))

  async function add() {
    const p = parseLink(link)
    if (!p) {
      error = 'That isn’t a pairing link.'
      return
    }
    error = ''
    try {
      await app.pair(p)
    } catch (e) {
      error = pairError(e)
    }
  }
</script>

<div class="home">
  <Cat mood={m.mood} size={168} />
  {#if inApp && app.devices.length === 0}
    <span class="wordmark">tofu</span>
    {#if app.localError}
      <p class="error">{app.localError}</p>
      <button class="btn primary" onclick={() => app.connectLocal()}>Try again</button>
    {:else}
      <p class="muted">Waking up…</p>
    {/if}
  {:else if onPhone && app.devices.length === 0}
    <span class="wordmark">tofu</span>
    <h1 class="title">Pair this phone</h1>
    <p class="muted">On your computer, open Tofu → Settings → Pair another device, and scan the code. Tailscale must be on.</p>
    <ScanButton big />
    <form onsubmit={(e) => (e.preventDefault(), add())}>
      <input class="field" placeholder="…or paste the link here" bind:value={link} />
    </form>
    {#if error}<p class="error">{error}</p>{/if}
  {:else if app.devices.length === 0}
    <span class="wordmark">tofu</span>
    <h1 class="title">Pair this browser</h1>
    <p class="muted">Run <code>tofu pair</code> on your computer and open the link it prints.</p>
    <form onsubmit={(e) => (e.preventDefault(), add())}>
      <input class="field" placeholder="…or paste the link here" bind:value={link} />
    </form>
    {#if error}<p class="error">{error}</p>{/if}
  {:else}
    {#if m.open}
      <button class="line link" onclick={() => (app.route = { name: 'session', ...m.open! })}>{m.line} →</button>
    {:else}
      <p class="line">{m.line}</p>
    {/if}
    <button class="btn primary big" onclick={() => (app.sheet = 'new')}>New session</button>
  {/if}
</div>

<style>
  .home {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 24px;
    text-align: center;
  }
  .wordmark {
    margin-top: -6px;
    font-size: 34px;
    font-weight: 850;
    letter-spacing: -0.03em;
  }
  .line {
    margin: 0;
    font-size: 17px;
    font-weight: 700;
    color: var(--fg-soft);
  }
  .link {
    border: 0;
    background: none;
    padding: 4px 10px;
    border-radius: 999px;
    color: var(--fg);
  }
  .link:hover {
    background: var(--bg-hover);
  }
  h1 {
    margin: 8px 0 0;
    font-size: 22px;
  }
  p {
    margin: 0;
  }
  form {
    width: min(380px, 100%);
    margin-top: 6px;
  }
  .big {
    height: 42px;
    padding: 0 26px;
    margin-top: 10px;
    font-size: 15px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  code {
    font-family: var(--font-mono);
    font-size: 13px;
    padding: 1px 6px;
    border-radius: 4px;
    background: var(--bg-side);
  }
</style>
