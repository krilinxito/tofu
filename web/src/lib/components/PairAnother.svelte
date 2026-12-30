<script lang="ts">
  import { dialog } from '../dialog.svelte'
  // Pairs another device with one of the computers, and lists the devices
  // each computer has paired (ADR 0019). A code works once, for five minutes;
  // the device that uses it gets a token of its own, revocable alone.
  import qrcode from 'qrcode-generator'
  import { onDestroy } from 'svelte'
  import type { PairedDevice } from '../api'
  import { onPhone, vault } from '../native'
  import { pairLink } from '../pairing'
  import { app } from '../state.svelte'
  import Icon from './Icon.svelte'

  let pairURL = $state(app.devices.find((d) => d.info?.url)?.url ?? app.devices[0]?.url ?? '')
  let code = $state<{ url: string; code: string; expires: number } | null>(null)
  let now = $state(Date.now())
  let copied = $state(false)
  let error = $state('')
  let busy = $state(false)
  let list = $state<PairedDevice[] | null>(null)
  let listError = $state('')

  const pairDev = $derived(app.dev(pairURL) ?? app.devices.find((d) => d.info?.url) ?? app.devices[0])
  const activeURL = $derived(pairDev?.url ?? '')
  // The daemon's own port, when this page talks to it directly.
  const port = $derived(/^http:\/\/(?:127\.0\.0\.1|localhost):(\d+)/.exec(activeURL)?.[1] ?? '47800')
  const live = $derived(code && code.url === activeURL && code.expires > now ? code : null)
  // Phones reach a computer through `tailscale serve` (DESIGN §12 S4).
  // Fall back to the device URL itself when it is already a Tailscale Serve HTTPS URL.
  const publicURL = $derived(
    pairDev?.info?.url || (pairDev && /^https:\/\/[^/]+\.ts\.net$/i.test(pairDev.url) ? pairDev.url : ''),
  )
  const link = $derived(live && publicURL ? pairLink(publicURL, live.code, pairDev?.name || '') : '')
  const left = $derived(live ? Math.max(0, Math.ceil((live.expires - now) / 1000)) : 0)
  const qr = $derived.by(() => {
    if (!link) return ''
    const q = qrcode(0, 'M')
    q.addData(link)
    q.make()
    return q.createSvgTag({ cellSize: 4, margin: 2, scalable: true })
  })

  const tick = setInterval(() => {
    now = Date.now()
    // While a code is up, show the device that uses it as soon as it does.
    if (live && Math.floor(now / 1000) % 4 === 0) load()
  }, 1000)
  onDestroy(() => clearInterval(tick))

  $effect(() => {
    void activeURL
    list = null
    load()
  })

  async function load() {
    const d = pairDev
    if (!d) return
    const target = d.url
    try {
      const xs = await d.api.pairedDevices()
      if (activeURL === target) {
        list = xs
        listError = ''
      }
    } catch (e) {
      if (activeURL === target) listError = e instanceof Error ? e.message : String(e)
    }
  }

  async function makeCode() {
    error = ''
    busy = true
    try {
      // On the phone, only after the fingerprint or PIN (ADR 0017).
      if (onPhone) {
        const r = await vault.confirm()
        if (r.status === 'cancelled') return
        if (r.status !== 'ok') throw new Error(r.message || "Couldn't check it's you.")
      }
      const d = pairDev
      if (!d) return
      const c = await d.api.newPairCode()
      code = { url: d.url, code: c.code, expires: c.expires }
      now = Date.now()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(link)
      copied = true
      setTimeout(() => (copied = false), 1500)
    } catch {
      error = 'Could not copy automatically — copy the link manually or scan the QR.'
    }
  }

  async function rename(x: PairedDevice) {
    const name = await dialog.text({ title: 'Name this device', input: x.name, ok: 'Rename', mood: 'wink' })
    if (!name || name === x.name) return
    try {
      await pairDev?.api.renameDevice(x.id, name)
      load()
    } catch (e) {
      listError = e instanceof Error ? e.message : String(e)
    }
  }

  async function revoke(x: PairedDevice) {
    const d = pairDev
    if (!d) return
    const who = x.current ? 'This device' : x.name
    if (!(await dialog.confirm({ title: `Revoke ${who}?`, body: `${who} will lose access to ${d.name}.`, ok: 'Revoke', danger: true }))) return
    try {
      await d.api.revokeDevice(x.id)
      if (x.current) app.unpair(d.url)
      else load()
    } catch (e) {
      listError = e instanceof Error ? e.message : String(e)
    }
  }

  function day(unix: number) {
    return unix ? new Date(unix * 1000).toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) : 'never'
  }
</script>

{#if app.devices.length > 0}
<section>
  <h3 class="label">Pair another device</h3>
  {#if app.devices.length > 1}
    <div class="seg">
      {#each app.devices as d (d.url)}
        <button class:sel={d.url === activeURL} onclick={() => (pairURL = d.url)}>{d.name || d.url}</button>
      {/each}
    </div>
  {/if}
  {#if !publicURL}
    <p class="muted small">
      {pairDev?.online === false ? `${pairDev.name} is unreachable.` : `Tailscale Serve isn’t active on ${pairDev?.name || 'this computer'} yet — run the command below so phones can reach it.`}
    </p>
  {:else if link}
    <div class="pair">
      <div class="qr">{@html qr}</div>
      <div class="pair-text">
        <p>Scan with your phone's camera, or paste the link in Tofu on another computer. It must be on your tailnet.</p>
        <button class="btn" onclick={copy}><Icon name={copied ? 'check' : 'copy'} size={14} />{copied ? 'Copied' : 'Copy link'}</button>
        <p class="muted small">Works once, for {Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')} more. Show it only to your own devices.</p>
      </div>
    </div>
  {:else}
    <div class="row">
      <span class="main muted small">Generate a fresh 5-minute code for each phone or laptop you want to pair.</span>
      <button class="btn" disabled={busy} onclick={makeCode}>
        <Icon name="scan-qr-code" size={14} />{code ? 'New pairing code' : app.devices.length > 1 ? `Show pairing code (${pairDev?.name || 'device'})` : 'Show pairing code'}
      </button>
    </div>
  {/if}
  {#if error}<p class="error">{error}</p>{/if}
  <p class="muted small">On the computer, run <code>tailscale serve --bg {port}</code> once.</p>

  {#if list?.length}
    <h4 class="label">Paired with {pairDev?.name}</h4>
    {#each list as x (x.id)}
      <div class="row">
        <span class="main">
          <span>{x.name}{#if x.current}<span class="muted"> · this device</span>{/if}</span>
          <span class="muted small">paired {day(x.created)} · last used {day(x.last_used)}</span>
        </span>
        <button class="btn icon" title="Rename" onclick={() => rename(x)}><Icon name="pencil" size={14} /></button>
        <button class="btn icon danger" title="Revoke" onclick={() => revoke(x)}><Icon name="x" size={15} /></button>
      </div>
    {/each}
  {/if}
  {#if listError}<p class="error">{listError}</p>{/if}
</section>
{/if}

<style>
  section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  h3 {
    margin: 0 0 10px;
    font-weight: 500;
  }
  h4 {
    margin: 14px 0 4px;
    font-weight: 500;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 6px 0;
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
  .error {
    color: var(--red);
    font-size: 13px;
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
