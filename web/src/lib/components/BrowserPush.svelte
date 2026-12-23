<script lang="ts">
  import { app } from '../state.svelte'
  import { webPush } from '../webPush.svelte'
  import Icon from './Icon.svelte'

  // Standard browser PWA Web Push using daemon VAPID keys (ADR 0031).
  // Works on Android Chrome & iOS Safari 16.4+ without ntfy or a native APK.
  let targetUrl = $state(webPush.deviceUrl || app.devices.find((d) => d.url === location.origin)?.url || app.devices[0]?.url || '')
  let status = $state('')
  let error = $state('')

  const online = $derived(app.devices.filter((d) => d.online !== false))
  const chosen = $derived(online.find((d) => d.url === targetUrl) ?? online.find((d) => d.url === location.origin) ?? online[0])
  const subscribedDev = $derived(app.devices.find((d) => d.url === webPush.deviceUrl))

  async function enable() {
    error = ''
    status = ''
    const r = await webPush.enable(app.devices, chosen?.url)
    if (r.ok) {
      status = `Subscribed to ${r.deviceName} — test notification sent.`
    } else if (r.error) {
      error = r.error
    }
  }

  async function disable() {
    error = ''
    status = ''
    const r = await webPush.disable(app.devices)
    if (r.ok) status = 'Browser push notifications turned off.'
    else if (r.error) error = r.error
  }
</script>

{#if webPush.supported}
  <section class="pwa-push">
    <div class="head">
      <h3 class="label">This browser (PWA Push — no ntfy)</h3>
      {#if webPush.enabled}
        <span class="hanko mono">Active</span>
      {/if}
    </div>
    <p class="muted small">
      Install Tofu from your browser menu (“Add to Home Screen”) and turn on standard encrypted Web Push — works on Android Chrome and iOS Safari without installing ntfy or an APK.
    </p>
    {#if online.length > 1}
      <div class="seg">
        {#each online as d (d.url)}
          <button class:sel={d.url === chosen?.url} onclick={() => (targetUrl = d.url)}>{d.name || d.url}</button>
        {/each}
      </div>
    {/if}
    {#if webPush.enabled && subscribedDev}
      <p class="muted small">Listening to <strong>{subscribedDev.name || subscribedDev.url}</strong>.</p>
    {/if}
    <div class="row">
      {#if webPush.enabled}
        <button class="btn" disabled={webPush.busy || !chosen} onclick={enable}>
          <Icon name="refresh-cw" size={14} />{chosen && chosen.url !== webPush.deviceUrl ? `Switch to ${chosen.name}` : 'Resync & test'}
        </button>
        <button class="btn danger" disabled={webPush.busy} onclick={disable}>Turn off</button>
      {:else}
        <button class="btn primary" disabled={webPush.busy || !chosen} onclick={enable}>
          <Icon name="zap" size={14} />{webPush.busy ? 'Enabling…' : 'Enable push notifications'}
        </button>
      {/if}
    </div>
    {#if status}<p class="ok small">{status}</p>{/if}
    {#if error}<p class="error small">{error}</p>{/if}
  </section>
{/if}

<style>
  .pwa-push {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  h3 {
    margin: 0;
    font-weight: 500;
  }
  .hanko {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--green) 48%, var(--line));
    border-bottom: 2px solid var(--green);
    background: color-mix(in srgb, var(--green) 9%, var(--bg-raise));
    color: var(--green);
  }
  p {
    margin: 0;
    line-height: 1.45;
  }
  .row {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }
  .ok {
    color: var(--green);
  }
  .error {
    color: var(--red);
  }
</style>
