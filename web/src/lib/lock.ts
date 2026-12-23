// The Android app's lock (ADR 0017). The paired devices, tokens included, live
// in the phone's vault, encrypted with a key that opens only with the
// fingerprint or the phone's PIN. While locked the page holds no token: the
// list is empty, nothing is connected and nothing is shown.
import type { Paired } from './api'
import type { Vault, VaultAnswer } from './native'
import { KEY, loadPaired, parsePaired } from './pairing'

/** Why the app is locked. */
export interface Locked {
  /** locked: waiting for Android biometric/PIN; pin: waiting for browser/PWA PIN;
   * no_lock: the phone has no screen lock; invalidated: the key is gone, pair again; failed: see message. */
  reason: 'locked' | 'pin' | 'no_lock' | 'invalidated' | 'failed'
  message: string
}

/** Back from the background after this long, the app asks again. */
export const RELOCK_MS = 2 * 60_000

function locked(a: VaultAnswer): Locked {
  const reason = a.status === 'cancelled' || a.status === 'ok' ? 'locked' : a.status
  return { reason, message: a.message ?? '' }
}

/**
 * Asks for the fingerprint or PIN and returns the paired devices, or why the
 * app stays locked.
 *
 * Devices an older version left in `storage` move into the vault first:
 * encrypting needs no prompt, so cancelling the prompt loses nothing. They
 * leave `storage` only once they were read back from the vault.
 */
export async function openVault(v: Vault, storage: Storage): Promise<Paired[] | Locked> {
  const s = await v.status()
  if (!s.secure) return { reason: 'no_lock', message: '' }
  const legacy = loadPaired(storage)
  if (legacy.length && !s.stored) {
    const r = await v.save(JSON.stringify(legacy))
    if (r.status !== 'ok') return locked(r)
  }
  const r = await v.unlock()
  if (r.status === 'invalidated') {
    // The phone forgot the key; the old copy goes too, it is unprotected.
    storage.removeItem(KEY)
    return locked(r)
  }
  if (r.status !== 'ok') return locked(r)
  const list = parsePaired(r.devices ?? '[]')
  // The vault was written by this version, so its copy of a device wins.
  const missing = legacy.filter((d) => !list.some((x) => x.url === d.url))
  if (!missing.length) {
    if (storage.getItem(KEY) !== null) storage.removeItem(KEY)
    return list
  }
  // The vault already had devices (a move cut short): add the rest; the old
  // copy goes the next time, once they read back.
  const merged = [...list, ...missing]
  await v.save(JSON.stringify(merged)).catch(() => {})
  return merged
}

/** Locks again when the app comes back after RELOCK_MS in the background. */
export class Relock {
  #hiddenAt: number | null = null
  /** An unlock is in progress: its PIN screen sends the app to the background. */
  busy = false

  hide(now: number) {
    if (!this.busy) this.#hiddenAt = now
  }

  /** Back on screen: whether it must lock. */
  show(now: number): boolean {
    const due = this.due(now)
    this.#hiddenAt = null
    return due
  }

  /** Hidden long enough (for a timer that runs while hidden). */
  due(now: number): boolean {
    return this.#hiddenAt !== null && now - this.#hiddenAt >= RELOCK_MS
  }

  reset() {
    this.#hiddenAt = null
  }
}
