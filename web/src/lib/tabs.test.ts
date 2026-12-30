import { describe, expect, it } from 'vitest'
import { pick, recall, remember, step, tabKey, target } from './tabs'

function mem() {
  const m = new Map<string, string>()
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), m }
}

const key = (o: Partial<KeyboardEvent>) =>
  ({ key: '', code: '', altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...o }) as KeyboardEvent

describe('tabs', () => {
  it('remembers the tab per device and session', () => {
    const s = mem()
    expect(recall('pc', 's1', s)).toBe('')
    remember('pc', 's1', 'a1', s)
    remember('pc', 's2', 'b1', s)
    remember('laptop', 's1', 'c1', s)
    expect(recall('pc', 's1', s)).toBe('a1')
    expect(recall('pc', 's2', s)).toBe('b1')
    expect(recall('laptop', 's1', s)).toBe('c1')
  })
  it('keeps only the newest choices', () => {
    const s = mem()
    for (let i = 0; i < 205; i++) remember('pc', `s${i}`, 'a', s)
    expect(recall('pc', 's0', s)).toBe('')
    expect(recall('pc', 's204', s)).toBe('a')
    remember('pc', 's5', 'b', s) // chosen again: now the newest
    for (let i = 205; i < 400; i++) remember('pc', `s${i}`, 'a', s)
    expect(recall('pc', 's5', s)).toBe('b')
    expect(Object.keys(JSON.parse(s.m.get('tofu.tabs')!))).toHaveLength(200)
  })
  it('survives bad storage', () => {
    const s = mem()
    s.setItem('tofu.tabs', '{not json')
    expect(recall('pc', 's1', s)).toBe('')
    s.setItem('tofu.tabs', '["a"]')
    expect(recall('pc', 's1', s)).toBe('')
    remember('pc', 's1', 'a', s)
    expect(recall('pc', 's1', s)).toBe('a')
    const full = { getItem: () => null, setItem: () => { throw new Error('full') } }
    expect(() => remember('pc', 's1', 'a', full)).not.toThrow()
  })
  it('picks the current, then the remembered, then the first tab', () => {
    expect(pick(['a', 'b'], 'b', '')).toBe('b')
    // The chosen agent went missing for a moment: its tab comes back with it.
    expect(pick(['b'], 'a', 'a')).toBe('b')
    expect(pick(['a', 'b'], 'b', 'a')).toBe('a')
    expect(pick(['a', 'b'], 'gone', 'b')).toBe('b')
    expect(pick(['a', 'b'], '', 'gone')).toBe('a')
    expect(pick([], 'a', 'a')).toBe('')
  })
  it('steps around', () => {
    expect(step(['a', 'b', 'c'], 'c', 1)).toBe('a')
    expect(step(['a', 'b', 'c'], 'a', -1)).toBe('c')
    expect(step(['a', 'b', 'c'], 'gone', 1)).toBe('b')
    expect(step([], 'a', 1)).toBe('')
  })
  it('reads the tab keys', () => {
    expect(tabKey(key({ key: 'Tab', ctrlKey: true }))).toEqual({ by: 1 })
    expect(tabKey(key({ key: 'Tab', ctrlKey: true, shiftKey: true }))).toEqual({ by: -1 })
    expect(tabKey(key({ key: '¡', code: 'Digit1', altKey: true }))).toEqual({ to: 0 })
    expect(tabKey(key({ key: '9', code: 'Digit9', altKey: true }))).toEqual({ to: -1 })
    expect(tabKey(key({ key: 'Tab' }))).toBeNull()
    expect(tabKey(key({ key: '1', code: 'Digit1' }))).toBeNull()
    expect(tabKey(key({ key: '1', code: 'Digit1', altKey: true, ctrlKey: true }))).toBeNull() // AltGr
    expect(tabKey(key({ key: '0', code: 'Digit0', altKey: true }))).toBeNull()
  })
  it('finds the tab a key goes to', () => {
    const ids = ['a', 'b', 'c']
    expect(target(ids, 'a', key({ code: 'Digit2', altKey: true }))).toBe('b')
    expect(target(ids, 'a', key({ code: 'Digit9', altKey: true }))).toBe('c')
    expect(target(ids, 'a', key({ code: 'Digit5', altKey: true }))).toBe('')
    expect(target(ids, 'c', key({ key: 'Tab', ctrlKey: true }))).toBe('a')
    expect(target(ids, 'a', key({ key: 'x' }))).toBe('')
    expect(target([], '', key({ key: 'Tab', ctrlKey: true }))).toBe('')
  })
})
