<script lang="ts">
  // The user's other computers on Tailscale that run Tofu and aren't paired
  // here yet (DESIGN §13.3). Found by a paired device; pairing still needs
  // the link from the other one.
  import { app } from '../state.svelte'
  import type { Peer } from '../types'

  let { onpick }: { onpick: () => void } = $props()

  let peers = $state<Peer[]>([])
  let picked = $state('')

  const api = $derived((app.devices.find((d) => app.isLocal(d.url) && d.online) ?? app.devices.find((d) => d.online))?.api)
  const found = $derived(peers.filter((p) => p.tofu && !app.dev(p.url)))

  $effect(() => {
    void app.wake
    if (!api) return
    let live = true
    api
      .peers()
      .then((ps) => live && (peers = ps))
      .catch(() => {}) // an older daemon, or no Tailscale
    return () => (live = false)
  })
</script>

{#each found as p (p.url)}
  <div class="peer">
    <span class="main">
      <span>{p.name}</span>
      <span class="muted small">
        {picked === p.url ? `On ${p.name}, open Tofu → Settings → Pair another device → Copy link, and paste it below.` : 'Runs Tofu on your Tailscale'}
      </span>
    </span>
    {#if picked !== p.url}
      <button class="btn" onclick={() => ((picked = p.url), onpick())}>Pair</button>
    {/if}
  </div>
{/each}

<style>
  .peer {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 6px 0 6px 19px;
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .small {
    font-size: 12px;
    line-height: 1.5;
  }
</style>
