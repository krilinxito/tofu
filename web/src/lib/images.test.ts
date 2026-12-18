import { describe, expect, it } from 'vitest'
import { composeWithImages, extractImages, isSupportedImage, shouldInterceptPaste } from './images'

function fakeFile(name: string, type: string, size = 120): File {
  const f = new File(['x'.repeat(size)], name, { type, lastModified: 1000 })
  return f
}

function fakeDT(files: File[], plain = ''): DataTransfer {
  const items = files.map((f) => ({ kind: 'file', type: f.type, getAsFile: () => f }))
  return {
    files,
    items,
    getData: (k: string) => (k === 'text/plain' ? plain : ''),
  } as unknown as DataTransfer
}

describe('image helpers', () => {
  it('accepts only PNG, JPEG, GIF and WebP', () => {
    expect(isSupportedImage({ name: 'a.png', type: 'image/png' })).toBe(true)
    expect(isSupportedImage({ name: 'b.webp', type: 'image/webp' })).toBe(true)
    expect(isSupportedImage({ name: 'c.svg', type: 'image/svg+xml' })).toBe(false)
    expect(isSupportedImage({ name: 'd.txt', type: 'text/plain' })).toBe(false)
    expect(isSupportedImage({ name: 'shot.jpg', type: '' })).toBe(true)
  })

  it('extracts deduplicated images and decides when to intercept paste', () => {
    const img = fakeFile('image.png', 'image/png')
    const txt = fakeFile('note.txt', 'text/plain')
    expect(extractImages(fakeDT([img, txt]))).toEqual([img])
    expect(shouldInterceptPaste(fakeDT([img], ''))).toBe(true)
    expect(shouldInterceptPaste(fakeDT([img], 'hello'))).toBe(false)
    expect(shouldInterceptPaste(fakeDT([txt], ''))).toBe(false)
  })

  it('composes mentions and message text cleanly', () => {
    expect(composeWithImages('fix this', [])).toBe('fix this')
    expect(composeWithImages('', ['@.tofu/attachments/img-1.png'])).toBe('@.tofu/attachments/img-1.png')
    expect(composeWithImages('fix this', ['@.tofu/attachments/img-1.png', '@.tofu/attachments/img-2.png'])).toBe(
      '@.tofu/attachments/img-1.png @.tofu/attachments/img-2.png\nfix this',
    )
  })
})
