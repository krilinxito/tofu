import { describe, expect, it } from 'vitest'
import {
  activeMention,
  buildAgentMentions,
  extractAllMentions,
  extractLeadingMention,
  filterAgentMentions,
  formatMentionSpec,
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

  it('parses natural-language and shorthand modifiers (effort, mode, worktree, cap, save-as-role)', () => {
    const opts = buildAgentMentions({ availableKinds: ['claude', 'agy'] })
    const nl = extractAllMentions(
      'quiero a @opus en high y auto que diseñe el combate y lo guarde como rol arquitecto, y @neon en bajo con worktree cap 15% para explorar',
      opts,
    )
    expect(nl).toHaveLength(2)
    expect(nl[0]).toMatchObject({
      handle: 'opus',
      model: 'opus',
      effort: 'high',
      mode: 'auto',
      saveAsRole: 'arquitecto',
    })
    expect(nl[1]).toMatchObject({
      handle: 'neon',
      model: 'gemini-4-neon-low',
      effort: 'low',
      worktree: true,
      stopPct: 15,
    })

    const short = extractAllMentions('@opus:max:turbo diseña y @neon:medium*2/20% implementa', opts)
    expect(short[0]).toMatchObject({ handle: 'opus', effort: 'max', mode: 'bypass' })
    expect(short[1]).toMatchObject({ handle: 'neon', model: 'gemini-4-neon-medium', max: 2, stopPct: 20 })
    expect(formatMentionSpec(short[0])).toBe('opus max turbo')
    expect(formatMentionSpec(short[1])).toBe('neon medium ×2 ≤20%')

    const lead = extractLeadingMention('@opus:max en auto revisa src/app.ts', opts)
    expect(lead?.option).toMatchObject({ handle: 'opus', effort: 'max', mode: 'auto' })
  })

  it('never leaks uninstalled providers (@neon, @carbon, @codex, @opencode) when only claude is installed', () => {
    const opts = buildAgentMentions({
      roleFiles: [
        { slug: 'frontend', kind: 'agy', note: 'UI', body: '' },
        { slug: 'reviewer', kind: 'claude', note: 'Review', body: '' },
        { slug: 'generic', kind: '', note: 'Any', body: '' },
      ],
      availableKinds: ['claude', 'shell'],
    })
    const handles = opts.map((o) => o.handle)
    expect(handles).toContain('opus')
    expect(handles).toContain('sonnet')
    expect(handles).toContain('claude')
    expect(handles).toContain('reviewer')
    expect(handles).toContain('generic')
    expect(handles).not.toContain('frontend')
    expect(handles).not.toContain('neon')
    expect(handles).not.toContain('carbon')
    expect(handles).not.toContain('agy')
    expect(handles).not.toContain('codex')
    expect(handles).not.toContain('opencode')

    // Empty availableKinds (e.g. only shell or none installed) must also leak nothing.
    const none = buildAgentMentions({ availableKinds: [] })
    expect(none).toEqual([])
  })
})
