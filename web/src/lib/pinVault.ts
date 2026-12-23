// Browser / PWA PIN Vault (ADR 0034): encrypts paired devices (including bearer
// tokens) in localStorage using Web Crypto PBKDF2-SHA256 + AES-256-GCM.
// While locked, zero plaintext tokens exist in storage or memory.
import type { Paired } from './api'
import { KEY as PAIRED_KEY, parsePaired, savePaired } from './pairing'

export const PIN_VAULT_KEY = 'tofu.pin_vault'
export const DEFAULT_ITERATIONS = 210_000
const PIN_RE = /^\d{4,8}$/

export interface PinVaultRecord {
  v: 1
  iter: number
  salt: string // base64
  iv: string // base64
  ct: string // base64
}

export interface UnlockedPinVault {
  key: CryptoKey
  salt: Uint8Array<ArrayBuffer>
  iter: number
  devices: Paired[]
}

export function isPinVaultSupported(): boolean {
  return typeof crypto !== 'undefined' && typeof crypto.subtle !== 'undefined' && typeof crypto.getRandomValues === 'function'
}

export function isValidPin(pin: string): boolean {
  return PIN_RE.test(pin.trim())
}

export function hasPinVault(storage: Storage = localStorage): boolean {
  try {
    return parseRecord(storage.getItem(PIN_VAULT_KEY)) !== null
  } catch {
    return false
  }
}

export function clearPinVault(storage: Storage = localStorage) {
  storage.removeItem(PIN_VAULT_KEY)
}

function toB64(bytes: Uint8Array): string {
  let bin = ''
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i])
  return btoa(bin)
}

function fromB64(s: string): Uint8Array<ArrayBuffer> {
  const bin = atob(s)
  const buf = new ArrayBuffer(bin.length)
  const out = new Uint8Array(buf)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function parseRecord(raw: string | null): PinVaultRecord | null {
  if (!raw) return null
  try {
    const o = JSON.parse(raw) as Partial<PinVaultRecord>
    if (
      o &&
      o.v === 1 &&
      typeof o.iter === 'number' &&
      o.iter >= 1000 &&
      typeof o.salt === 'string' &&
      typeof o.iv === 'string' &&
      typeof o.ct === 'string'
    ) {
      return o as PinVaultRecord
    }
    return null
  } catch {
    return null
  }
}

async function deriveKey(pin: string, salt: Uint8Array<ArrayBuffer>, iter: number): Promise<CryptoKey> {
  const base = await crypto.subtle.importKey('raw', new TextEncoder().encode(pin), 'PBKDF2', false, ['deriveKey'])
  return crypto.subtle.deriveKey(
    { name: 'PBKDF2', salt, iterations: iter, hash: 'SHA-256' },
    base,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
}

async function encryptWithKey(
  devices: Paired[],
  key: CryptoKey,
  salt: Uint8Array<ArrayBuffer>,
  iter: number,
): Promise<PinVaultRecord> {
  const ivBuf = new ArrayBuffer(12)
  const iv = new Uint8Array(ivBuf)
  crypto.getRandomValues(iv)
  const plain = new TextEncoder().encode(JSON.stringify(devices))
  const ctBuf = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plain)
  return {
    v: 1,
    iter,
    salt: toB64(salt),
    iv: toB64(iv),
    ct: toB64(new Uint8Array(ctBuf)),
  }
}

/**
 * Enables PIN protection: derives a fresh AES-256-GCM key from `pin`, encrypts
 * `devices` into `tofu.pin_vault`, and wipes plaintext `tofu.devices`.
 */
export async function setupPinVault(
  pin: string,
  devices: Paired[],
  storage: Storage = localStorage,
  iter = DEFAULT_ITERATIONS,
): Promise<UnlockedPinVault> {
  if (!isPinVaultSupported()) throw new Error('Web Crypto requires HTTPS (Tailscale) or localhost.')
  const clean = pin.trim()
  if (!isValidPin(clean)) throw new Error('PIN must be 4 to 8 digits.')
  const saltBuf = new ArrayBuffer(16)
  const salt = new Uint8Array(saltBuf)
  crypto.getRandomValues(salt)
  const key = await deriveKey(clean, salt, iter)
  const rec = await encryptWithKey(devices, key, salt, iter)
  storage.setItem(PIN_VAULT_KEY, JSON.stringify(rec))
  storage.removeItem(PAIRED_KEY)
  return { key, salt, iter, devices: devices.slice() }
}

/**
 * Unlocks an existing PIN vault and returns the decrypted devices plus the
 * in-memory AES key for subsequent saves while unlocked.
 * Throws Error('wrong_pin') if the PIN does not decrypt the vault.
 */
export async function unlockPinVault(pin: string, storage: Storage = localStorage): Promise<UnlockedPinVault> {
  if (!isPinVaultSupported()) throw new Error('Web Crypto requires HTTPS (Tailscale) or localhost.')
  const rec = parseRecord(storage.getItem(PIN_VAULT_KEY))
  if (!rec) throw new Error('no_vault')
  const clean = pin.trim()
  if (!isValidPin(clean)) throw new Error('wrong_pin')
  const salt = fromB64(rec.salt)
  const iv = fromB64(rec.iv)
  const ct = fromB64(rec.ct)
  const key = await deriveKey(clean, salt, rec.iter)
  let plainBuf: ArrayBuffer
  try {
    plainBuf = await crypto.subtle.decrypt({ name: 'AES-GCM', iv }, key, ct)
  } catch {
    throw new Error('wrong_pin')
  }
  const devices = parsePaired(new TextDecoder().decode(plainBuf))
  // Ensure no stale plaintext copy remains.
  if (storage.getItem(PAIRED_KEY) !== null) storage.removeItem(PAIRED_KEY)
  return { key, salt, iter: rec.iter, devices }
}

/** Re-encrypts `devices` using the currently unlocked in-memory key + fresh IV. */
export async function saveToPinVault(
  devices: Paired[],
  unlocked: Pick<UnlockedPinVault, 'key' | 'salt' | 'iter'>,
  storage: Storage = localStorage,
): Promise<void> {
  const rec = await encryptWithKey(devices, unlocked.key, unlocked.salt, unlocked.iter)
  storage.setItem(PIN_VAULT_KEY, JSON.stringify(rec))
  if (storage.getItem(PAIRED_KEY) !== null) storage.removeItem(PAIRED_KEY)
}

/** Verifies the current PIN, restores plaintext `tofu.devices`, and deletes the vault. */
export async function disablePinVault(currentPin: string, storage: Storage = localStorage): Promise<Paired[]> {
  const unlocked = await unlockPinVault(currentPin, storage)
  savePaired(unlocked.devices, storage)
  storage.removeItem(PIN_VAULT_KEY)
  return unlocked.devices
}

/** Progressive cooldown (ms) after repeated failed PIN attempts. */
export function pinBackoffMs(failures: number): number {
  if (failures < 5) return 0
  if (failures === 5) return 5_000
  if (failures === 6) return 15_000
  return 30_000
}
