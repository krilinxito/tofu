import { describe, expect, it } from 'vitest'
import { stateFor } from './editor'
import { decodeText, draft, projectPath } from './text'

const bytes = (s: string) => new TextEncoder().encode(s)

describe('text files', () => {
  it('come out of the editor byte for byte', () => {
    for (const s of ['', 'a', 'a\n', 'a\nb\n', 'a\r\nb\r\n', 'a\r\nb\nc\r\n', '\uFEFFa\r\n', 'a\rb\n', 'ñ 🐱\n\n\n', 'a\u2028b\n']) {
      const f = decodeText(bytes(s))
      expect(f.readonly).toBe('')
      const out = stateFor(f.text, f.eol).sliceDoc()
      expect(bytes(out), JSON.stringify(s)).toEqual(bytes(s))
    }
  })
  it('keep their line endings when edited', () => {
    const f = decodeText(bytes('a\r\nb\r\n'))
    const st = stateFor(f.text, f.eol)
    const next = st.update({ changes: { from: 1, insert: st.toText('x\r\ny') } }).state
    expect(next.sliceDoc()).toBe('ax\r\ny\r\nb\r\n')
  })
  it('are read-only if they are not UTF-8', () => {
    const f = decodeText(new Uint8Array([0x61, 0xf1, 0x61]))
    expect(f.text).toBe('aña')
    expect(f.readonly).not.toBe('')
  })
})

describe('drafts', () => {
  it('belong to one file on one device', () => {
    draft.set('d', 'p', 'a.txt', { text: 'x', etag: '1' })
    expect(draft.get('d', 'p', 'a.txt')?.text).toBe('x')
    expect(draft.get('other', 'p', 'a.txt')).toBeUndefined()
    draft.drop('d', 'p', 'a.txt')
    expect(draft.get('d', 'p', 'a.txt')).toBeUndefined()
  })
})

describe('projectPath', () => {
  it('follows relative paths inside the project only', () => {
    expect(projectPath('docs/a.md', 'img/x%20y.png')).toBe('docs/img/x y.png')
    expect(projectPath('docs/a.md', '../README.md#top')).toBe('README.md')
    expect(projectPath('docs/a.md', '/web/x.ts')).toBe('web/x.ts')
    for (const bad of ['../../x', 'https://x.y/z', '//host/x', '#top', 'data:image/png;base64,x', 'C:/x']) expect(projectPath('docs/a.md', bad)).toBe('')
  })
})
