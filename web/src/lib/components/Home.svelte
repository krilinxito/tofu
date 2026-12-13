<script lang="ts">
  import { app } from '../state.svelte'
  import { parseLink } from '../pairing'
  import Logo from './Logo.svelte'

  let link = $state('')
  let error = $state('')

  function add() {
    const p = parseLink(link)
    if (!p) {
      error = 'That isn’t a pairing link.'
      return
    }
    app.pair(p)
  }
</script>

<div class="home">
  <Logo size={72} />
  {#if app.devices.length === 0}
    <h1 class="title">Pair this browser</h1>
    <p class="muted">Run <code>tofu pair</code> on your computer and open the link it prints.</p>
    <form onsubmit={(e) => (e.preventDefault(), add())}>
      <input class="field" placeholder="…or paste the link here" bind:value={link} />
    </form>
    {#if error}<p class="error">{error}</p>{/if}
  {:else}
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
    gap: 14px;
    padding: 24px;
    text-align: center;
  }
  h1 {
    margin: 8px 0 0;
    font-size: 26px;
  }
  p {
    margin: 0;
  }
  form {
    width: min(380px, 100%);
    margin-top: 6px;
  }
  .big {
    height: 38px;
    padding: 0 22px;
    margin-top: 6px;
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
