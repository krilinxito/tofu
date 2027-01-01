import { describe, expect, it } from 'vitest'
import { fromHash, toHash, type Route } from './route'

describe('routes', () => {
  it('round-trips', () => {
    const rs: Route[] = [
      { name: 'home' },
      { name: 'studio' },
      { name: 'session', device: 'https://pc.tail0000.ts.net', id: '01JABC' },
      { name: 'projects', device: undefined, project: undefined },
      { name: 'projects', device: 'http://127.0.0.1:47800', project: undefined },
      { name: 'projects', device: 'http://127.0.0.1:47800', project: 'tofu' },
      { name: 'projects', device: 'http://127.0.0.1:47800', project: 'tofu', tab: 'files' },
      { name: 'projects', device: 'http://127.0.0.1:47800', project: 'tofu', tab: 'board' },
      { name: 'settings' },
      { name: 'usage' },
      { name: 'extensions' },
      { name: 'guide' },
    ]
    for (const r of rs) expect(fromHash(toHash(r))).toEqual(r)
  })
  it('falls back to home', () => {
    for (const h of ['', '#', '#/nope', '#/p/d/x/nope', '#/s/only-one', '#/s/%E0%A4%A/x', `#pair=${'a'.repeat(64)}`]) {
      expect(fromHash(h)).toEqual({ name: 'home' })
    }
  })
})
