import { describe, expect, it } from 'vitest'
import { ROW, ctrlChar } from './keys'

describe('keys', () => {
  it('maps ctrl characters', () => {
    expect(ctrlChar('c')).toBe('\x03')
    expect(ctrlChar('C')).toBe('\x03')
    expect(ctrlChar('[')).toBe('\x1b')
    expect(ctrlChar('d')).toBe('\x04')
    expect(ctrlChar('1')).toBe('1')
    expect(ctrlChar('ab')).toBe('ab')
  })
  it('has the keys DESIGN §13.2 asks for', () => {
    const labels = ROW.map((k) => k.label)
    for (const k of ['Esc', 'Tab', 'Ctrl', '↑', '↓', '←', '→', '|', '/', '~']) expect(labels).toContain(k)
  })
})
