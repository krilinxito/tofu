import type { Dev } from './state.svelte'

// Shared browser PWA Web Push controller (ADR 0031).
// Coordinates state between Settings (BrowserPush) and the mobile PwaPrompt
// banner, detects VAPID key mismatches, and unregisters on disable/unpair.
const LEGACY_KEY = 'tofu.webpushed'
const STATE_KEY = 'tofu.webpushed.v2'

interface StoredPush {
  deviceUrl: string
  phoneId: string
}

function loadStored(): StoredPush | null {
  try {
    const raw = localStorage.getItem(STATE_KEY)
    if (raw) {
      const p = JSON.parse(raw) as Partial<StoredPush>
      if (p.deviceUrl) return { deviceUrl: p.deviceUrl, phoneId: p.phoneId ?? '' }
    }
    if (localStorage.getItem(LEGACY_KEY) === '1') {
      return { deviceUrl: location.origin, phoneId: '' }
    }
  } catch {
    /* ignore */
  }
  return null
}

function saveStored(s: StoredPush | null) {
  try {
    if (!s) {
      localStorage.removeItem(STATE_KEY)
      localStorage.removeItem(LEGACY_KEY)
    } else {
      localStorage.setItem(STATE_KEY, JSON.stringify(s))
      localStorage.setItem(LEGACY_KEY, '1')
    }
  } catch {
    /* ignore */
  }
}

export function b64urlToUint8(s: string): Uint8Array<ArrayBuffer> {
  const pad = '='.repeat((4 - (s.length % 4)) % 4)
  const bin = atob((s + pad).replace(/-/g, '+').replace(/_/g, '/'))
  const buf = new ArrayBuffer(bin.length)
  const out = new Uint8Array(buf)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

export function bytesToB64url(buf: ArrayBuffer | null | undefined): string {
  if (!buf) return ''
  const bytes = new Uint8Array(buf)
  let bin = ''
  for (const b of bytes) bin += String.fromCharCode(b)
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

class WebPush {
  readonly supported =
    typeof window !== 'undefined' && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window

  #stored = $state<StoredPush | null>(loadStored())
  busy = $state(false)

  get enabled(): boolean {
    return !!this.#stored
  }

  get deviceUrl(): string {
    return this.#stored?.deviceUrl ?? ''
  }

  get phoneId(): string {
    return this.#stored?.phoneId ?? ''
  }

  async enable(devices: Dev[], preferredUrl?: string): Promise<{ ok: boolean; deviceName?: string; error?: string }> {
    if (!this.supported) return { ok: false, error: 'Web Push is not supported in this browser.' }
    if (this.busy) return { ok: false }
    this.busy = true
    try {
      const perm = await Notification.requestPermission()
      if (perm !== 'granted') {
        return { ok: false, error: 'Notification permission was denied by the browser.' }
      }
      const reg = await navigator.serviceWorker.register('/sw.js')
      await navigator.serviceWorker.ready

      const online = devices.filter((d) => d.online !== false)
      if (!online.length) {
        return { ok: false, error: 'No online device to subscribe to.' }
      }
      // Browser PushManager allows one applicationServerKey per origin; prefer
      // the requested device, then current origin daemon, then first online.
      const target =
        (preferredUrl ? online.find((d) => d.url === preferredUrl) : undefined) ??
        online.find((d) => d.url === location.origin) ??
        online[0]

      const { public_key } = await target.api.vapidKey()
      let sub = await reg.pushManager.getSubscription()
      if (sub) {
        const existingKey = bytesToB64url(sub.options?.applicationServerKey)
        if (existingKey && existingKey !== public_key) {
          // Daemon rotated VAPID keys or user switched target device: recreate subscription.
          await this.#unregisterPrevious(devices, target.url)
          await sub.unsubscribe().catch(() => {})
          sub = null
        }
      }
      if (!sub) {
        sub = await reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: b64urlToUint8(public_key),
        })
      }
      const key = bytesToB64url(sub.getKey('p256dh'))
      const auth = bytesToB64url(sub.getKey('auth'))
      const name = /Android|iPhone|iPad/i.test(navigator.userAgent) ? 'Phone browser (PWA)' : 'Browser (PWA)'
      const res = await target.api.addPhone({
        endpoint: sub.endpoint,
        key,
        auth,
        device: target.url,
        name,
        test: true,
      })
      if (res.error) {
        return { ok: false, error: res.error }
      }
      const next: StoredPush = { deviceUrl: target.url, phoneId: res.id || '' }
      this.#stored = next
      saveStored(next)
      return { ok: true, deviceName: target.name || target.url }
    } catch (e) {
      return { ok: false, error: e instanceof Error ? e.message : String(e) }
    } finally {
      this.busy = false
    }
  }

  async disable(devices: Dev[]): Promise<{ ok: boolean; error?: string }> {
    if (!this.supported || this.busy) return { ok: false }
    this.busy = true
    try {
      await this.#unregisterPrevious(devices)
      const reg = await navigator.serviceWorker.getRegistration('/sw.js')
      const sub = await reg?.pushManager.getSubscription()
      if (sub) await sub.unsubscribe().catch(() => {})
      this.#stored = null
      saveStored(null)
      return { ok: true }
    } catch (e) {
      return { ok: false, error: e instanceof Error ? e.message : String(e) }
    } finally {
      this.busy = false
    }
  }

  async forgetDevice(dev: Dev) {
    if (!this.#stored || this.#stored.deviceUrl !== dev.url) return
    if (this.#stored.phoneId) {
      await dev.api.removePhone(this.#stored.phoneId).catch(() => {})
    }
    this.#stored = null
    saveStored(null)
    if (this.supported) {
      const reg = await navigator.serviceWorker.getRegistration('/sw.js').catch(() => undefined)
      const sub = await reg?.pushManager.getSubscription().catch(() => null)
      if (sub) await sub.unsubscribe().catch(() => {})
    }
  }

  async #unregisterPrevious(devices: Dev[], skipUrl?: string) {
    if (!this.#stored?.phoneId) return
    if (skipUrl && this.#stored.deviceUrl === skipUrl) return
    const prev = devices.find((d) => d.url === this.#stored!.deviceUrl)
    if (prev) await prev.api.removePhone(this.#stored.phoneId).catch(() => {})
  }
}

export const webPush = new WebPush()
