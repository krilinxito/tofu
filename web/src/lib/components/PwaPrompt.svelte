<script lang="ts">
  import { onMount } from 'svelte'
  import { isPinVaultSupported } from '../pinVault'
  import { app } from '../state.svelte'
  import { inApp, onPhone } from '../native'
  import { webPush } from '../webPush.svelte'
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
  const showPush = $derived(
    isBrowser &&
      isMobile &&
      !app.locked &&
      !showInstall &&
      webPush.supported &&
      !webPush.enabled &&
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

  async function enablePush() {
    if (!webPush.supported || busy || webPush.busy) return
    busy = true
    note = ''
    try {
      const r = await webPush.enable(app.devices)
      if (r.ok) {
        app.notify('Push notifications enabled!', 'happy')
      } else if (Notification.permission === 'denied') {
        pushDismissed = true
        setFlag(DISMISS_PUSH)
      } else if (r.error) {
        note = r.error
      }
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
    z-index: var(--z-float, 40);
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
