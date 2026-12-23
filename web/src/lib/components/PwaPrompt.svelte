<script lang="ts">
  import { onMount } from 'svelte'
  import { isPinVaultSupported } from '../pinVault'
  import { app } from '../state.svelte'
  import { inApp, onPhone } from '../native'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // Automatic mobile PWA install & 1-tap VAPID push banner (ADR 0031).
  // Appears automatically when opening Tofu from a mobile browser so users get
  // an app-like install + push notifications without ntfy or manual APK setup.
  interface BeforeInstallPromptEvent extends Event {
    prompt(): Promise<void>
    userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
  }

  const DISMISS_INSTALL = 'tofu.pwa.install.dismissed'
  const DISMISS_PUSH = 'tofu.pwa.push.dismissed'
  const DISMISS_PIN = 'tofu.pwa.pin.dismissed'
  const PUSH_KEY = 'tofu.webpushed'

  const isBrowser = typeof window !== 'undefined' && !inApp && !onPhone
  const isMobile = isBrowser && (/Android|iPhone|iPad|iPod|Mobile/i.test(navigator.userAgent) || matchMedia('(pointer: coarse)').matches)
  const isIOS = isBrowser && /iPhone|iPad|iPod/i.test(navigator.userAgent)

  let standalone = $state(
    isBrowser && (matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true),
  )
  let deferred = $state<BeforeInstallPromptEvent | null>(null)
  let installDismissed = $state(readFlag(DISMISS_INSTALL))
  let pushDismissed = $state(readFlag(DISMISS_PUSH))
  let pinDismissed = $state(readFlag(DISMISS_PIN))
  let pushEnabled = $state(readFlag(PUSH_KEY))
  let busy = $state(false)
  let note = $state('')

  function readFlag(k: string): boolean {
    try {
      return localStorage.getItem(k) === '1'
    } catch {
      return false
    }
  }
  function setFlag(k: string) {
    try {
      localStorage.setItem(k, '1')
    } catch {
      /* ignore */
    }
  }

  onMount(() => {
    if (!isBrowser) return
    // Register the PWA Service Worker automatically so Chrome offers native install.
    if ('serviceWorker' in navigator) {
      navigator.serviceWorker.register('/sw.js').catch(() => {})
    }
    const onPrompt = (e: Event) => {
      e.preventDefault()
      deferred = e as BeforeInstallPromptEvent
    }
    const onInstalled = () => {
      standalone = true
      deferred = null
      app.notify('Tofu installed on your home screen!', 'happy')
    }
    window.addEventListener('beforeinstallprompt', onPrompt)
    window.addEventListener('appinstalled', onInstalled)
    return () => {
      window.removeEventListener('beforeinstallprompt', onPrompt)
      window.removeEventListener('appinstalled', onInstalled)
    }
  })

  const showInstall = $derived(isBrowser && isMobile && !app.locked && !standalone && !installDismissed)
  const pushSupported =
    isBrowser && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
  const showPush = $derived(
    isBrowser &&
      isMobile &&
      !app.locked &&
      !showInstall &&
      pushSupported &&
      !pushEnabled &&
      !pushDismissed &&
      app.devices.some((d) => d.online !== false) &&
      Notification.permission !== 'denied',
  )
  const showPin = $derived(
    isBrowser &&
      isMobile &&
      !app.locked &&
      !showInstall &&
      !showPush &&
      isPinVaultSupported() &&
      !app.pinEnabled &&
      !pinDismissed &&
      app.devices.length > 0 &&
      app.route.name !== 'settings',
  )

  async function installNow() {
    if (!deferred || busy) return
    busy = true
    try {
      await deferred.prompt()
      const choice = await deferred.userChoice
      if (choice.outcome === 'accepted') {
        standalone = true
      } else {
        installDismissed = true
        setFlag(DISMISS_INSTALL)
      }
      deferred = null
    } finally {
      busy = false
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

  async function enablePush() {
    if (!pushSupported || busy) return
    busy = true
    note = ''
    try {
      const perm = await Notification.requestPermission()
      if (perm !== 'granted') {
        pushDismissed = true
        setFlag(DISMISS_PUSH)
        return
      }
      const reg = await navigator.serviceWorker.register('/sw.js')
      await navigator.serviceWorker.ready
      const online = app.devices.filter((d) => d.online !== false)
      const primary = online.find((d) => d.url === location.origin) ?? online[0]
      if (!primary) return
      const { public_key } = await primary.api.vapidKey()
      let sub = await reg.pushManager.getSubscription()
      if (!sub) {
        sub = await reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: b64urlToUint8(public_key),
        })
      }
      const res = await primary.api.addPhone({
        endpoint: sub.endpoint,
        key: bytesToB64url(sub.getKey('p256dh')),
        auth: bytesToB64url(sub.getKey('auth')),
        device: primary.url,
        name: 'Phone browser (PWA)',
        test: true,
      })
      if (res.error) {
        note = res.error
      } else {
        pushEnabled = true
        setFlag(PUSH_KEY)
        app.notify('Push notifications enabled!', 'happy')
      }
    } catch (e) {
      note = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
</script>

{#if showInstall}
  <aside class="pwa-banner surface" role="region" aria-label="Install Tofu app">
    <Cat mood="wink" size={44} />
    <div class="copy">
      <strong>Install Tofu on this phone</strong>
      {#if deferred}
        <span class="muted small">Full-screen app + instant push notifications, no APK or ntfy needed.</span>
      {:else if isIOS}
        <span class="muted small">Tap <strong>Share</strong> → <strong>Add to Home Screen</strong> for full-screen &amp; notifications.</span>
      {:else}
        <span class="muted small">Tap browser menu <strong>⋮</strong> → <strong>Install app</strong> for full-screen &amp; push alerts.</span>
      {/if}
    </div>
    {#if deferred}
      <button class="btn primary small-btn" disabled={busy} onclick={installNow}>
        <Icon name="download" size={14} />{busy ? 'Installing…' : 'Install'}
      </button>
    {/if}
    <button
      class="btn icon small-btn"
      title="Dismiss"
      onclick={() => {
        installDismissed = true
        setFlag(DISMISS_INSTALL)
      }}
    >
      <Icon name="x" size={15} />
    </button>
  </aside>
{:else if showPush}
  <aside class="pwa-banner surface" role="region" aria-label="Enable push notifications">
    <Cat mood="happy" size={44} />
    <div class="copy">
      <strong>Get notified when agents need you</strong>
      <span class="muted small">{note || 'Native encrypted Web Push — works without ntfy.'}</span>
    </div>
    <button class="btn primary small-btn" disabled={busy} onclick={enablePush}>
      <Icon name="zap" size={14} />{busy ? 'Enabling…' : 'Enable'}
    </button>
    <button
      class="btn icon small-btn"
      title="Dismiss"
      onclick={() => {
        pushDismissed = true
        setFlag(DISMISS_PUSH)
      }}
    >
      <Icon name="x" size={15} />
    </button>
  </aside>
{:else if showPin}
  <aside class="pwa-banner surface" role="region" aria-label="Protect phone with PIN">
    <Cat mood="secret" size={44} />
    <div class="copy">
      <strong>Protect this phone with a PIN</strong>
      <span class="muted small">Encrypts paired tokens (AES-256) and auto-locks after 2 min away.</span>
    </div>
    <button
      class="btn primary small-btn"
      onclick={() => {
        pinDismissed = true
        setFlag(DISMISS_PIN)
        app.route = { name: 'settings' }
      }}
    >
      <Icon name="lock" size={13} />Set PIN
    </button>
    <button
      class="btn icon small-btn"
      title="Dismiss"
      onclick={() => {
        pinDismissed = true
        setFlag(DISMISS_PIN)
      }}
    >
      <Icon name="x" size={15} />
    </button>
  </aside>
{/if}

<style>
  .pwa-banner {
    position: fixed;
    left: 10px;
    right: 10px;
    bottom: calc(10px + env(safe-area-inset-bottom));
    z-index: 40;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 10px 10px 12px;
    border-radius: 16px;
    border: var(--stroke) solid var(--ink);
    background: var(--bg-raise);
    box-shadow: var(--shadow);
  }
  .copy {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .copy strong {
    font-size: 13.5px;
    line-height: 1.25;
  }
  .small-btn {
    height: 32px;
    padding: 0 12px;
    font-size: 12.5px;
    flex: none;
  }
</style>
