<script lang="ts">
  import { app } from '../state.svelte'
  import Icon from './Icon.svelte'

  // Standard browser PWA Web Push using daemon VAPID keys (ADR 0031).
  // Works on Android Chrome & iOS Safari 16.4+ without ntfy or a native APK.
  const KEY = 'tofu.webpushed'
  const supported = typeof window !== 'undefined' && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window

  let enabled = $state(loadState())
  let busy = $state(false)
  let status = $state('')
  let error = $state('')

  function loadState(): boolean {
    try {
      return localStorage.getItem(KEY) === '1'
    } catch {
      return false
    }
  }

  function b64urlToUint8(s: string): Uint8Array<ArrayBuffer> {
    const pad = '='.repeat((4 - (s.length % 4)) % 4)
    const bin = atob((s + pad).replace(/-/g, '+').replace(/_/g, '/'))
    const buf = new ArrayBuffer(bin.length)
    const out = new Uint8Array(buf)
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
    return out
  }

  function bytesToB64url(buf: ArrayBuffer | null): string {
    if (!buf) return ''
    const bytes = new Uint8Array(buf)
    let bin = ''
    for (const b of bytes) bin += String.fromCharCode(b)
    return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
  }

  async function enable() {
    if (!supported || busy) return
    busy = true
    error = ''
    status = ''
    try {
      const perm = await Notification.requestPermission()
      if (perm !== 'granted') {
        error = 'Notification permission was denied by the browser.'
        return
      }
      const reg = await navigator.serviceWorker.register('/sw.js')
      await navigator.serviceWorker.ready

      const online = app.devices.filter((d) => d.online !== false)
      if (!online.length) {
        error = 'No online device to subscribe to.'
        return
      }
      // Browser PushManager takes one applicationServerKey per origin; use the
      // primary daemon's VAPID public key (or current origin daemon first).
      const primary = online.find((d) => d.url === location.origin) ?? online[0]
      const { public_key } = await primary.api.vapidKey()
      let sub = await reg.pushManager.getSubscription()
      if (!sub) {
        sub = await reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: b64urlToUint8(public_key),
        })
      }
      const key = bytesToB64url(sub.getKey('p256dh'))
      const auth = bytesToB64url(sub.getKey('auth'))
      const name = /Android|iPhone|iPad/i.test(navigator.userAgent) ? 'Phone browser (PWA)' : 'Browser (PWA)'
      const res = await primary.api.addPhone({
        endpoint: sub.endpoint,
        key,
        auth,
        device: primary.url,
        name,
        test: true,
      })
      if (res.error) {
        error = res.error
      } else {
        enabled = true
        localStorage.setItem(KEY, '1')
        status = `Subscribed to ${primary.name || primary.url} — test notification sent.`
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  async function disable() {
    if (!supported || busy) return
    busy = true
    error = ''
    status = ''
    try {
      const reg = await navigator.serviceWorker.getRegistration('/sw.js')
      const sub = await reg?.pushManager.getSubscription()
      if (sub) await sub.unsubscribe()
      enabled = false
      localStorage.removeItem(KEY)
      status = 'Browser push notifications turned off.'
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
</script>

{#if supported}
  <section class="pwa-push">
    <h3 class="label">This browser (PWA Push — no ntfy)</h3>
    <p class="muted small">
      Install Tofu from your browser menu (“Add to Home Screen”) and turn on standard Web Push notifications — works on Android Chrome and iOS Safari without installing ntfy or an APK.
    </p>
    <div class="row">
      {#if enabled}
        <button class="btn" disabled={busy} onclick={enable}><Icon name="refresh-cw" size={14} />Resync &amp; test</button>
        <button class="btn danger" disabled={busy} onclick={disable}>Turn off</button>
      {:else}
        <button class="btn primary" disabled={busy || !app.devices.length} onclick={enable}>
          <Icon name="zap" size={14} />{busy ? 'Enabling…' : 'Enable push notifications'}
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
