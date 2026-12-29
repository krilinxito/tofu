import { describe, expect, it } from 'vitest'
import {
  activeMention,
  buildAgentMentions,
  extractAllMentions,
  extractLeadingMention,
  filterAgentMentions,
  insertMention,
} from './mentions'
import type { Agent } from './types'

describe('file & agent @mentions', () => {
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

  it('builds deduplicated agent/role/provider mentions with live agents first', () => {
    const live = [{ id: 'a1', kind: 'agy', role: 'coder', state: 'idle' } as Agent]
    const opts = buildAgentMentions({
      liveAgents: live,
      roleFiles: [{ slug: 'shader', kind: 'agy', note: 'GLSL expert', body: 'Write shaders' }],
      availableKinds: ['claude', 'agy'],
    })
    expect(opts[0]).toMatchObject({ handle: 'coder', agentId: 'a1', group: 'live' })
    expect(opts.some((o) => o.handle === 'shader' && o.group === 'role')).toBe(true)
    expect(opts.some((o) => o.handle === 'opus' && o.kind === 'claude')).toBe(true)
    expect(opts.some((o) => o.handle === 'neon' && o.kind === 'agy')).toBe(true)
    expect(opts.some((o) => o.handle === 'codex')).toBe(false) // not in availableKinds
  })

  it('filters mentions and extracts leading & multi-agent mentions cleanly', () => {
    const opts = buildAgentMentions({ availableKinds: ['claude', 'agy'] })
    expect(filterAgentMentions(opts, 'ne')[0]?.handle).toBe('neon')

    const lead = extractLeadingMention('@neon escribe los shaders de agua', opts)
    expect(lead?.option.handle).toBe('neon')
    expect(lead?.body).toBe('escribe los shaders de agua')
    expect(extractLeadingMention('hola @neon', opts)).toBeNull()

    const multi = extractAllMentions('@opus diseña la arquitectura y @neon implementa los tests (no foo@bar.com)', opts)
    expect(multi.map((x) => x.handle)).toEqual(['opus', 'neon'])
  })
})
