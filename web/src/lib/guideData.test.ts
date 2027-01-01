import { describe, expect, it } from 'vitest'
import { defaultGuideLang, filterChatRules, filterGuideChapters, GUIDE_COPY } from './guideData'

describe('guideData', () => {
  it('provides complete bilingual EN and ES handbooks with aligned chapters, chat-vs-UI rules, and click paths', () => {
    const enIds = GUIDE_COPY.en.chapters.map((c) => c.id)
    const esIds = GUIDE_COPY.es.chapters.map((c) => c.id)
    expect(enIds).toEqual(esIds)
    expect(enIds).toContain('concepts')
    expect(enIds).toContain('orchestra')
    expect(enIds).toContain('roblox')
    expect(enIds).toContain('power')

    expect(GUIDE_COPY.en.chatRules.map((r) => r.id)).toEqual(GUIDE_COPY.es.chatRules.map((r) => r.id))
    expect(GUIDE_COPY.en.quickGoals.map((g) => g.chapterId)).toEqual(GUIDE_COPY.es.quickGoals.map((g) => g.chapterId))

    for (const lang of ['en', 'es'] as const) {
      expect(GUIDE_COPY[lang].chatRules.some((r) => r.mode === 'button')).toBe(true)
      expect(GUIDE_COPY[lang].chatRules.some((r) => r.mode === 'chat')).toBe(true)
      for (const ch of GUIDE_COPY[lang].chapters) {
        expect(ch.cards.length).toBeGreaterThan(0)
        expect(ch.cards.every((c) => (c.where?.length ?? 0) > 0)).toBe(true)
      }
    }
  })

  it('filters chapters and chat-vs-UI rules accurately by search term and mode', () => {
    expect(defaultGuideLang('es-CL')).toBe('es')
    expect(defaultGuideLang('en-US')).toBe('en')
    expect(defaultGuideLang('')).toBe('en')

    const robloxHits = filterGuideChapters(GUIDE_COPY.es.chapters, 'roblox')
    expect(robloxHits.some((c) => c.id === 'roblox')).toBe(true)

    const wtHits = filterGuideChapters(GUIDE_COPY.en.chapters, 'worktree')
    expect(wtHits.some((c) => c.id === 'concepts')).toBe(true)

    const btnOnly = filterChatRules(GUIDE_COPY.es.chatRules, '', 'button')
    expect(btnOnly.length).toBeGreaterThan(4)
    expect(btnOnly.every((r) => r.mode === 'button')).toBe(true)

    const rewindRule = filterChatRules(GUIDE_COPY.en.chatRules, 'rewind', 'all')
    expect(rewindRule.some((r) => r.id === 'undo-mistake')).toBe(true)

    expect(filterGuideChapters(GUIDE_COPY.en.chapters, 'zzzz-nonexistent-term')).toEqual([])
  })
})
