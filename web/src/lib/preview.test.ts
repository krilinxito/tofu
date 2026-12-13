import { describe, expect, it } from 'vitest'
import { MAX_TEXT, humanSize, looksBinary, previewKind } from './preview'

describe('preview', () => {
  it('picks a viewer by extension and size', () => {
    expect(previewKind('a.PNG', 10)).toBe('image')
    expect(previewKind('logo.svg', 10)).toBe('image')
    expect(previewKind('doc.pdf', 10)).toBe('pdf')
    expect(previewKind('a.mp3', 10)).toBe('audio')
    expect(previewKind('a.webm', 10)).toBe('video')
    expect(previewKind('main.go', 10)).toBe('text')
    expect(previewKind('Makefile', 10)).toBe('text')
    expect(previewKind('big.log', MAX_TEXT + 1)).toBe('large')
  })
  it('detects binary content', () => {
    expect(looksBinary(new TextEncoder().encode('hello'))).toBe(false)
    expect(looksBinary(new Uint8Array([104, 0, 105]))).toBe(true)
  })
  it('formats sizes', () => {
    expect(humanSize(12)).toBe('12 B')
    expect(humanSize(2048)).toBe('2.0 KB')
    expect(humanSize(3 * 1024 * 1024)).toBe('3.0 MB')
  })
})
