import { describe, expect, it } from 'vitest'
import type { Paired } from './api'
import { openVault, Relock, RELOCK_MS } from './lock'
import type { Vault, VaultAnswer } from './native'
import { KEY } from './pairing'

const A: Paired = { url: 'https://a.ts.net', token: 'a'.repeat(64), name: 'a' }
const B: Paired = { url: 'https://b.ts.net', token: 'b'.repeat(64), name: 'b' }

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

/** The phone's vault: `prompt` says what the user does at the prompt. */
class FakeVault implements Vault {
  secure = true
  data: string | null = null
  prompt: VaultAnswer['status'] = 'ok'
  prompts = 0
  async status() {
    return { secure: this.secure, stored: this.data !== null }
  }
  async save(data: string): Promise<VaultAnswer> {
    if (!this.secure) return { status: 'no_lock' }
    this.data = data
    return { status: 'ok' }
  }
  async unlock(): Promise<VaultAnswer> {
    if (!this.secure) return { status: 'no_lock' }
    if (this.data === null) return { status: 'ok', devices: '[]' }
    this.prompts++
    if (this.prompt === 'invalidated') this.data = null
    if (this.prompt !== 'ok') return { status: this.prompt, message: this.prompt === 'failed' ? 'boom' : '' }
    return { status: 'ok', devices: this.data! }
  }
  async confirm(): Promise<VaultAnswer> {
    return { status: this.prompt }
  }
  async reset(): Promise<VaultAnswer> {
    this.data = null
    return { status: 'ok' }
  }
}

function legacy(...ds: Paired[]) {
  const s = new Mem()
  s.setItem(KEY, JSON.stringify(ds))
  return s
}

describe('openVault', () => {
  it('opens the vault with the fingerprint or PIN', async () => {
    const v = new FakeVault()
    v.data = JSON.stringify([A])
    expect(await openVault(v, new Mem())).toEqual([A])
    expect(v.prompts).toBe(1)
  })

  it('needs no prompt with nothing to protect', async () => {
    const v = new FakeVault()
    expect(await openVault(v, new Mem())).toEqual([])
    expect(v.prompts).toBe(0)
  })

  it('stays locked when the prompt is cancelled', async () => {
    const v = new FakeVault()
    v.data = JSON.stringify([A])
    v.prompt = 'cancelled'
    expect(await openVault(v, new Mem())).toEqual({ reason: 'locked', message: '' })
  })

  it('moves an older version’s devices into the vault, then forgets them', async () => {
    const v = new FakeVault()
    const s = legacy(A, B)
    expect(await openVault(v, s)).toEqual([A, B])
    expect(JSON.parse(v.data!)).toEqual([A, B])
    expect(s.getItem(KEY)).toBeNull()
  })

  it('keeps the old copy when the prompt is cancelled during the move', async () => {
    const v = new FakeVault()
    const s = legacy(A)
    v.prompt = 'cancelled'
    expect(await openVault(v, s)).toEqual({ reason: 'locked', message: '' })
    expect(s.getItem(KEY)).not.toBeNull()
    expect(JSON.parse(v.data!)).toEqual([A]) // already encrypted
    // Next time it finishes, without pairing again.
    v.prompt = 'ok'
    expect(await openVault(v, s)).toEqual([A])
    expect(s.getItem(KEY)).toBeNull()
  })

  it('adds devices the vault lacks, and forgets the old copy once read back', async () => {
    const v = new FakeVault()
    v.data = JSON.stringify([{ ...A, token: 'c'.repeat(64) }])
    const s = legacy(A, B)
    // The vault's own copy of A wins; B is added.
    expect(await openVault(v, s)).toEqual([{ ...A, token: 'c'.repeat(64) }, B])
    expect(s.getItem(KEY)).not.toBeNull()
    expect(await openVault(v, s)).toEqual([{ ...A, token: 'c'.repeat(64) }, B])
    expect(s.getItem(KEY)).toBeNull()
  })

  it('never stores tokens without a screen lock', async () => {
    const v = new FakeVault()
    v.secure = false
    const s = legacy(A)
    expect(await openVault(v, s)).toEqual({ reason: 'no_lock', message: '' })
    expect(v.data).toBeNull()
    expect(v.prompts).toBe(0)
  })

  it('asks to pair again when the key is gone, and drops the old copy', async () => {
    const v = new FakeVault()
    v.data = JSON.stringify([A])
    v.prompt = 'invalidated'
    const s = legacy(B)
    expect(await openVault(v, s)).toEqual({ reason: 'invalidated', message: '' })
    expect(s.getItem(KEY)).toBeNull()
    // No loop: the next open has nothing to unlock.
    v.prompt = 'ok'
    expect(await openVault(v, s)).toEqual([])
  })

  it('says why it failed', async () => {
    const v = new FakeVault()
    v.data = JSON.stringify([A])
    v.prompt = 'failed'
    expect(await openVault(v, new Mem())).toEqual({ reason: 'failed', message: 'boom' })
  })
})

describe('Relock', () => {
  it('locks after two minutes in the background', () => {
    const r = new Relock()
    r.hide(0)
    expect(r.show(RELOCK_MS - 1)).toBe(false)
    r.hide(0)
    expect(r.due(RELOCK_MS)).toBe(true)
    expect(r.show(RELOCK_MS)).toBe(true)
    expect(r.show(10 * RELOCK_MS)).toBe(false) // counted once
  })

  it('ignores the background an unlock causes (its PIN screen)', () => {
    const r = new Relock()
    r.busy = true
    r.hide(0)
    r.busy = false
    expect(r.show(5 * RELOCK_MS)).toBe(false)
  })
})
