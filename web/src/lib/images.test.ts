import { describe, expect, it } from 'vitest'
import {
  composeWithImages,
  extractAttachments,
  extractImages,
  formatFileSize,
  isSupportedAttachment,
  isSupportedImage,
  shouldInterceptAttachmentPaste,
  shouldInterceptPaste,
} from './images'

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

describe('image & attachment helpers', () => {
  it('accepts only PNG, JPEG, GIF and WebP as images', () => {
    expect(isSupportedImage({ name: 'a.png', type: 'image/png' })).toBe(true)
    expect(isSupportedImage({ name: 'b.webp', type: 'image/webp' })).toBe(true)
    expect(isSupportedImage({ name: 'c.svg', type: 'image/svg+xml' })).toBe(false)
    expect(isSupportedImage({ name: 'd.txt', type: 'text/plain' })).toBe(false)
    expect(isSupportedImage({ name: 'shot.jpg', type: '' })).toBe(true)
  })

  it('accepts safe documents, text, code and images as attachments', () => {
    expect(isSupportedAttachment({ name: 'spec.pdf', type: 'application/pdf' })).toBe(true)
    expect(isSupportedAttachment({ name: 'plan.docx', type: '' })).toBe(true)
    expect(isSupportedAttachment({ name: 'data.csv', type: 'text/csv' })).toBe(true)
    expect(isSupportedAttachment({ name: 'notes.md', type: 'text/markdown' })).toBe(true)
    expect(isSupportedAttachment({ name: 'shot.png', type: 'image/png' })).toBe(true)
    expect(isSupportedAttachment({ name: 'evil.exe', type: '' })).toBe(false)
    expect(isSupportedAttachment({ name: 'xss.svg', type: 'image/svg+xml' })).toBe(false)
    expect(formatFileSize(500)).toBe('500 B')
    expect(formatFileSize(2048)).toBe('2.0 KB')
    expect(formatFileSize(3 * 1024 * 1024)).toBe('3.0 MB')
  })

  it('extracts deduplicated images and attachments and decides when to intercept paste', () => {
    const img = fakeFile('image.png', 'image/png')
    const pdf = fakeFile('spec.pdf', 'application/pdf')
    const exe = fakeFile('app.exe', 'application/octet-stream')
    expect(extractImages(fakeDT([img, pdf]))).toEqual([img])
    expect(extractAttachments(fakeDT([img, pdf, exe]))).toEqual([img, pdf])
    expect(shouldInterceptPaste(fakeDT([img], ''))).toBe(true)
    expect(shouldInterceptPaste(fakeDT([img], 'hello'))).toBe(false)
    expect(shouldInterceptPaste(fakeDT([pdf], ''))).toBe(false)
    expect(shouldInterceptAttachmentPaste(fakeDT([pdf], ''))).toBe(true)
    expect(shouldInterceptAttachmentPaste(fakeDT([pdf], 'hello'))).toBe(false)
  })

  it('does not duplicate a pasted image when items and files have different lastModified timestamps', () => {
    const fromItem = new File(['x'.repeat(512)], 'image.png', { type: 'image/png', lastModified: 1001 })
    const fromFiles = new File(['x'.repeat(512)], 'image.png', { type: 'image/png', lastModified: 1005 })
    const dt = {
      items: [{ kind: 'file', type: 'image/png', getAsFile: () => fromItem }],
      files: [fromFiles],
      getData: () => '',
    } as unknown as DataTransfer
    expect(extractImages(dt)).toEqual([fromItem])
    expect(extractAttachments(dt)).toEqual([fromItem])
  })

  it('falls back to dt.files when dt.items has no file entries', () => {
    const img = fakeFile('shot.png', 'image/png')
    const dt = {
      items: [],
      files: [img],
      getData: () => '',
    } as unknown as DataTransfer
    expect(extractAttachments(dt)).toEqual([img])
  })

  it('composes mentions and message text cleanly', () => {
    expect(composeWithImages('fix this', [])).toBe('fix this')
    expect(composeWithImages('', ['@.tofu/attachments/img-1.png'])).toBe('@.tofu/attachments/img-1.png')
    expect(composeWithImages('fix this', ['@.tofu/attachments/img-1.png', '@.tofu/attachments/spec-2.pdf'])).toBe(
      '@.tofu/attachments/img-1.png @.tofu/attachments/spec-2.pdf\nfix this',
    )
  })
})
