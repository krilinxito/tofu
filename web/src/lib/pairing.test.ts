import { describe, expect, it } from 'vitest'
import { loadPaired, pairLink, parseFragment, parseLink, savePaired, upsert } from './pairing'

const T = 'a'.repeat(64)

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

describe('pairing', () => {
  it('parses fragments', () => {
    expect(parseFragment(`#pair=${T}&name=pc`)).toEqual({ token: T, name: 'pc' })
    expect(parseFragment(`#token=${T.toUpperCase()}`)).toEqual({ token: T, name: '' })
    for (const bad of ['', '#', '#pair=short', `#pair=${T}x`, `#pair=${'g'.repeat(64)}`]) {
      expect(parseFragment(bad)).toBeNull()
    }
  })

  it('parses links and round-trips', () => {
    const d = parseLink(`https://pc.tail0000.ts.net/#pair=${T}&name=desk`)
    expect(d).toEqual({ url: 'https://pc.tail0000.ts.net', token: T, name: 'desk' })
    expect(parseLink(pairLink('https://pc.tail0000.ts.net/', d!))).toEqual(d)
    expect(parseLink(`https://laptop.tail0000.ts.net/#pair=${T}`)?.name).toBe('laptop')
    expect(parseLink('not a url')).toBeNull()
    expect(parseLink(`javascript:alert(1)#pair=${T}`)).toBeNull()
    expect(parseLink('https://pc.tail0000.ts.net/')).toBeNull()
  })

  it('upserts by origin, keeping a known name', () => {
    let l = upsert([], { url: 'https://a', token: T, name: 'a' })
    l = upsert(l, { url: 'https://a', token: 'b'.repeat(64), name: '' })
    expect(l).toEqual([{ url: 'https://a', token: 'b'.repeat(64), name: 'a' }])
    expect(upsert(l, { url: 'https://b', token: T, name: 'b' })).toHaveLength(2)
  })

  it('stores only valid entries', () => {
    const s = new Mem()
    savePaired([{ url: 'https://a', token: T, name: 'a' }], s)
    expect(loadPaired(s)).toEqual([{ url: 'https://a', token: T, name: 'a' }])
    s.setItem('tofu.devices', JSON.stringify([{ url: 'x', token: 'bad' }, null, 3]))
    expect(loadPaired(s)).toEqual([])
    s.setItem('tofu.devices', '{oops')
    expect(loadPaired(s)).toEqual([])
  })
})
