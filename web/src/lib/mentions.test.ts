import { describe, expect, it } from 'vitest'
import { activeMention, insertMention } from './mentions'

describe('file @mentions', () => {
  it('detects active @query at start or after whitespace, ignoring emails', () => {
    expect(activeMention('@', 1)).toEqual({ start: 0, end: 1, query: '' })
    expect(activeMention('check @src/api', 14)).toEqual({ start: 6, end: 14, query: 'src/api' })
    expect(activeMention('email foo@bar.com', 17)).toBeNull()
    expect(activeMention('check @src/api now', 18)).toBeNull()
    expect(activeMention('line1\n@read', 11)).toEqual({ start: 6, end: 11, query: 'read' })
  })

  it('replaces the active span cleanly with a trailing space', () => {
    const span = activeMention('check @api please', 10)!
    expect(insertMention('check @api please', span, 'src/lib/api.ts')).toEqual({
      text: 'check @src/lib/api.ts please',
      cursor: 21,
    })
    const endSpan = activeMention('fix @api', 8)!
    expect(insertMention('fix @api', endSpan, 'src/api.ts')).toEqual({
      text: 'fix @src/api.ts ',
      cursor: 16,
    })
  })
})
