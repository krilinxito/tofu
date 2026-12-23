import { describe, expect, it } from 'vitest'
import type { Paired } from './api'
import { KEY as PAIRED_KEY, loadPaired, savePaired } from './pairing'
import {
  PIN_VAULT_KEY,
  clearPinVault,
  disablePinVault,
  hasPinVault,
  isValidPin,
  pinBackoffMs,
  saveToPinVault,
  setupPinVault,
  unlockPinVault,
} from './pinVault'

const A: Paired = { url: 'https://pc.tail1234.ts.net', token: 'a'.repeat(64), name: 'studio-pc' }
const B: Paired = { url: 'https://lap.tail1234.ts.net', token: 'b'.repeat(64), name: 'laptop' }

class Mem implements Storage {
  m = new Map<string, string>()
  get length() {
    return this.m.size
  }
  clear() {
    this.m.clear()
  }
  getItem(k: string) {
    return this.m.get(k) ?? null
  }
  key(i: number) {
    return [...this.m.keys()][i] ?? null
  }
  removeItem(k: string) {
    this.m.delete(k)
  }
  setItem(k: string, v: string) {
    this.m.set(k, v)
  }
}

describe('pinVault', () => {
  it('validates 4 to 8 digit numeric PINs', () => {
    expect(isValidPin('1234')).toBe(true)
    expect(isValidPin('004219')).toBe(true)
    expect(isValidPin('12345678')).toBe(true)
    expect(isValidPin('123')).toBe(false)
    expect(isValidPin('123456789')).toBe(false)
    expect(isValidPin('12ab')).toBe(false)
  })

  it('encrypts devices with AES-GCM, removes plaintext tokens, and unlocks with the right PIN', async () => {
    const s = new Mem()
    savePaired([A], s)
    expect(s.getItem(PAIRED_KEY)).not.toBeNull()

    // Use low iteration count in unit tests for speed (real app defaults to 210,000).
    const unlocked = await setupPinVault('4829', [A], s, 2000)
    expect(hasPinVault(s)).toBe(true)
    expect(s.getItem(PAIRED_KEY)).toBeNull()
    expect(s.getItem(PIN_VAULT_KEY)).not.toContain(A.token)

    // Wrong PIN fails cleanly.
    await expect(unlockPinVault('0000', s)).rejects.toThrow('wrong_pin')

    // Right PIN decrypts the exact paired list.
    const opened = await unlockPinVault('4829', s)
    expect(opened.devices).toEqual([A])

    // Saving a second device re-encrypts with a fresh IV and keeps plaintext absent.
    const beforeRaw = s.getItem(PIN_VAULT_KEY)
    await saveToPinVault([A, B], unlocked, s)
    expect(s.getItem(PIN_VAULT_KEY)).not.toBe(beforeRaw)
    expect(s.getItem(PAIRED_KEY)).toBeNull()

    const reopened = await unlockPinVault('4829', s)
    expect(reopened.devices).toEqual([A, B])
  })

  it('disables PIN vault only with current PIN and restores plaintext devices', async () => {
    const s = new Mem()
    await setupPinVault('2580', [A, B], s, 2000)
    await expect(disablePinVault('9999', s)).rejects.toThrow('wrong_pin')
    expect(hasPinVault(s)).toBe(true)

    const restored = await disablePinVault('2580', s)
    expect(restored).toEqual([A, B])
    expect(hasPinVault(s)).toBe(false)
    expect(loadPaired(s)).toEqual([A, B])

    clearPinVault(s)
    expect(hasPinVault(s)).toBe(false)
  })

  it('applies progressive backoff after 5 wrong attempts', () => {
    expect(pinBackoffMs(0)).toBe(0)
    expect(pinBackoffMs(4)).toBe(0)
    expect(pinBackoffMs(5)).toBe(5000)
    expect(pinBackoffMs(6)).toBe(15000)
    expect(pinBackoffMs(7)).toBe(30000)
  })
})
