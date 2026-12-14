import { describe, expect, it } from 'vitest'
import { MAX_TEXT, clock, drawsWave, humanSize, looksBinary, previewKind } from './preview'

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
  it('draws waves of what fits in memory', () => {
    expect(drawsWave('a.mp3', 10e6)).toBe(true)
    expect(drawsWave('a.mp3', 50e6)).toBe(false)
    expect(drawsWave('a.WAV', 50e6)).toBe(true)
  })
  it('formats times', () => {
    expect([0, 9.9, 65, 3725, NaN, Infinity].map(clock)).toEqual(['0:00', '0:09', '1:05', '1:02:05', '0:00', '0:00'])
  })
  it('formats sizes', () => {
    expect(humanSize(12)).toBe('12 B')
    expect(humanSize(2048)).toBe('2.0 KB')
    expect(humanSize(3 * 1024 * 1024)).toBe('3.0 MB')
  })
})
