import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { deviceLabel, loadPaired, pairError, pairLink, parseFragment, parseLink, savePaired, upsert } from './pairing'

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

  it('parses one-time codes first', () => {
    const C = '0123456789abcdef'.repeat(2)
    expect(parseFragment(`#code=${C.toUpperCase()}&name=pc`)).toEqual({ code: C, name: 'pc' })
    expect(parseFragment(`#code=${C}&pair=${T}`)).toEqual({ code: C, name: '' })
    for (const bad of ['#code=short', `#code=${C}0`, `#code=${'g'.repeat(32)}`]) expect(parseFragment(bad)).toBeNull()
    const link = pairLink('https://pc.tail0000.ts.net/', C, 'desk pc')
    expect(link).toBe(`https://pc.tail0000.ts.net/#code=${C}&name=desk+pc`)
    expect(parseLink(link)).toEqual({ url: 'https://pc.tail0000.ts.net', code: C, name: 'desk pc' })
  })

  it('parses links', () => {
    const d = parseLink(`https://pc.tail0000.ts.net/#pair=${T}&name=desk`)
    expect(d).toEqual({ url: 'https://pc.tail0000.ts.net', token: T, name: 'desk' })
    expect(parseLink(`https://laptop.tail0000.ts.net/#pair=${T}`)?.name).toBe('laptop')
    expect(parseLink('not a url')).toBeNull()
    expect(parseLink(`javascript:alert(1)#pair=${T}`)).toBeNull()
    expect(parseLink('https://pc.tail0000.ts.net/')).toBeNull()
  })

  it('names this device', () => {
    const phone = 'Mozilla/5.0 (Linux; Android 11; Redmi Note 8 Build/RKQ1.201004.002; wv) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36'
    expect(deviceLabel(phone, 'phone')).toBe('Tofu on Redmi Note 8')
    expect(deviceLabel('Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 Chrome/120.0 Mobile', 'phone')).toBe('Tofu on a phone')
    const win = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36'
    expect(deviceLabel(win, 'browser')).toBe('Chrome on Windows')
    expect(deviceLabel(win + ' Edg/120.0', 'browser')).toBe('Edge on Windows')
    expect(deviceLabel(win, 'desktop')).toBe('Tofu app on Windows')
    expect(deviceLabel('Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0', 'browser')).toBe('Firefox on Linux')
  })

  it('explains pairing failures', () => {
    expect(pairError(new ApiError(403, 'bad_code', 'x'))).toMatch(/used or has expired/)
    expect(pairError(new ApiError(429, 'too_many', 'x'))).toMatch(/Wait a minute/)
    expect(pairError(new ApiError(403, 'forbidden', 'x'))).toMatch(/owner/)
    expect(pairError(new TypeError('Failed to fetch'))).toMatch(/Tailscale/)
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
