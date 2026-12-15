<script lang="ts">
  import qrcode from 'qrcode-generator'
  import { app, type Theme } from '../state.svelte'
  import { pairLink, parseLink } from '../pairing'
  import Alerts from './Alerts.svelte'
  import Icon from './Icon.svelte'
  import Peers from './Peers.svelte'
  import ThisApp from './ThisApp.svelte'
  import ThisPhone from './ThisPhone.svelte'
  import ScanButton from './ScanButton.svelte'
  import { inApp, onPhone, vault } from '../native'
  import type { IconName } from '../icons'

  let link = $state('')
  let linkField = $state<HTMLInputElement>()
  let linkError = $state('')
  let pairURL = $state(app.devices.find((d) => d.info?.url)?.url ?? app.devices[0]?.url ?? '')
  let copied = $state(false)
  // On the phone the code is shown only after the fingerprint or PIN (ADR 0017).
  let revealed = $state(!onPhone)
  let revealError = $state('')

  async function reveal() {
    revealError = ''
    try {
      const r = await vault.confirm()
      if (r.status === 'ok') revealed = true
      else if (r.status !== 'cancelled') revealError = r.message || "Couldn't check it's you."
    } catch (e) {
      revealError = String(e)
    }
  }

  const pairDev = $derived(app.dev(pairURL))
  // Phones reach a daemon through `tailscale serve` (DESIGN §12 S4).
  const phoneLink = $derived(pairDev?.info?.url ? pairLink(pairDev.info.url, { ...pairDev.api.dev, name: pairDev.name }) : '')
  const qr = $derived.by(() => {
    if (!phoneLink || !revealed) return ''
    const q = qrcode(0, 'M')
    q.addData(phoneLink)
    q.make()
    return q.createSvgTag({ cellSize: 4, margin: 2, scalable: true })
  })

  function add() {
    const p = parseLink(link)
    if (!p) {
      linkError = 'Not a pairing link. Copy it from Settings on that device, or run `tofu pair` there.'
      return
    }
    app.pair(p)
    link = ''
    linkError = ''
  }

  async function copy() {
    await navigator.clipboard.writeText(phoneLink)
    copied = true
    setTimeout(() => (copied = false), 1500)
  }

  const themes: [Theme, IconName, string][] = [
    ['system', 'monitor', 'System'],
    ['light', 'sun', 'Light'],
    ['dark', 'moon', 'Dark'],
  ]
</script>

<div class="settings scroll">
  <header>
    {#if app.narrow}
      <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
        <Icon name="arrow-left" size={18} />
      </button>
    {/if}
    <h2 class="title">Settings</h2>
  </header>

  <div class="content">
    <section>
      <h3 class="label">Devices</h3>
      {#each app.devices as d (d.url)}
        <div class="row">
          <span class="led" class:off={d.online === false}></span>
          <span class="main">
            <span>{d.name || 'device'}</span>
            <span class="muted small mono">{d.url}</span>
          </span>
          <span class="muted small">{d.online === false ? d.error : d.info ? `v${d.info.version} · ${d.info.mux}` : ''}</span>
          {#if !inApp || !app.isLocal(d.url)}
          <button class="btn icon danger" title="Forget this device" onclick={() => confirm(`Forget ${d.name}?`) && app.unpair(d.url)}>
            <Icon name="x" size={15} />
          </button>
          {/if}
        </div>
      {/each}
      {#if app.localError}
        <div class="row">
          <span class="main error">{app.localError}</span>
          <button class="btn" onclick={() => app.connectLocal()}>Try again</button>
        </div>
      {/if}
      <Peers onpick={() => linkField?.focus()} />
      <form class="add" onsubmit={(e) => (e.preventDefault(), add())}>
        <input class="field" placeholder="Paste a pairing link" bind:value={link} bind:this={linkField} />
        <button class="btn primary" disabled={!link.trim()}>Add</button>
      </form>
      {#if linkError}<p class="error">{linkError}</p>{/if}
      {#if onPhone}<div class="scan"><ScanButton /></div>{/if}
    </section>

    <section>
      <h3 class="label">Pair another device</h3>
      {#if app.devices.length > 1}
        <div class="seg">
          {#each app.devices as d (d.url)}
            <button class:sel={d.url === pairURL} onclick={() => (pairURL = d.url)}>{d.name || d.url}</button>
          {/each}
        </div>
      {/if}
      {#if phoneLink && !revealed}
        <div class="row">
          <span class="main muted small">The code contains this device's token.</span>
          <button class="btn" onclick={reveal}><Icon name="eye" size={14} />Show pairing code</button>
        </div>
        {#if revealError}<p class="error">{revealError}</p>{/if}
      {:else if phoneLink}
        <div class="pair">
          <div class="qr">{@html qr}</div>
          <div class="pair-text">
            <p>Scan with your phone's camera, or paste the link in Tofu on another computer. It must be on your tailnet.</p>
            <button class="btn" onclick={copy}><Icon name={copied ? 'check' : 'copy'} size={14} />{copied ? 'Copied' : 'Copy link'}</button>
            <p class="muted small">The code contains this device's token. Show it only to your own devices.</p>
          </div>
        </div>
      {:else}
        <p class="muted small">
          {pairDev?.online === false ? `${pairDev.name} is unreachable.` : 'Tailscale isn’t running on this device, so phones can’t reach it yet.'}
        </p>
      {/if}
      <p class="muted small">On the device, run <code>tailscale serve --bg 47800</code> once.</p>
    </section>

    {#if onPhone}<ThisPhone />{/if}
    <Alerts />
    {#if inApp}<ThisApp />{/if}

    <section>
      <h3 class="label">Theme</h3>
      <div class="seg">
        {#each themes as [t, icon, label] (t)}
          <button class:sel={app.theme === t} onclick={() => app.setTheme(t)}><Icon name={icon} size={14} />{label}</button>
        {/each}
      </div>
    </section>
  </div>
</div>

<style>
  .settings {
    height: 100%;
  }
  header {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 52px;
    padding: 0 16px;
    border-bottom: 1px solid var(--line);
  }
  h2 {
    margin: 0;
    font-size: 17px;
  }
  .content {
    max-width: 640px;
    padding: 8px 24px 40px;
  }
  section {
    padding: 18px 0;
  }
  .content section:not(:first-child) {
    border-top: 1px solid var(--line);
  }
  h3 {
    margin: 0 0 10px;
    font-weight: 500;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 6px 0;
  }
  .led {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--green);
  }
  .led.off {
    background: var(--muted);
    opacity: 0.5;
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .small {
    font-size: 12px;
  }
  .add {
    display: flex;
    gap: 6px;
    margin-top: 10px;
  }
  .add .btn {
    height: 36px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  .scan {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 10px;
  }
  .pair {
    display: flex;
    gap: 20px;
    align-items: flex-start;
  }
  .qr {
    width: 168px;
    flex: none;
    padding: 6px;
    background: #fff;
    border-radius: 10px;
    line-height: 0;
  }
  .qr :global(svg) {
    width: 100%;
    height: auto;
  }
  .pair-text p {
    margin: 0 0 10px;
  }
  .pair-text .btn {
    margin: 0 0 10px -10px;
  }
  code {
    font-family: var(--font-mono);
    font-size: 12px;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--bg-side);
    color: var(--fg-soft);
  }
</style>
