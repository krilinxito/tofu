import { describe, expect, it } from 'vitest'
import { ANTI_SLOP_SKILL_MD, ANTI_SLOP_SKILL_SLUG, encodeUTF8Base64 } from './antiSlopSkill'
import { BUILTIN_ROLES, allRolePresets, deleteCustomRole, saveCustomRole } from './roles'
import { teamProblem } from './team'

describe('roles', () => {
  it('provides valid built-in role presets including Anti-Slop Verifier', () => {
    expect(BUILTIN_ROLES.length).toBeGreaterThanOrEqual(6)
    expect(BUILTIN_ROLES.some((p) => p.id === 'builtin:verifier' && p.member.fresh)).toBe(true)
    for (const p of BUILTIN_ROLES) {
      expect(teamProblem([{ role: 'orchestrator', kind: 'claude' }, { ...p.member }])).toBe('')
    }
  })

  it('encodes the opt-in anti-slop skill cleanly as UTF-8 base64', () => {
    expect(ANTI_SLOP_SKILL_SLUG).toBe('anti-slop')
    expect(ANTI_SLOP_SKILL_MD).toContain('name: anti-slop')
    const decoded = new TextDecoder().decode(Uint8Array.from(atob(encodeUTF8Base64(ANTI_SLOP_SKILL_MD)), (c) => c.charCodeAt(0)))
    expect(decoded).toBe(ANTI_SLOP_SKILL_MD)
  })

  it('saves, lists, and deletes custom role presets', () => {
    const store = new Map<string, string>()
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => store.set(k, v),
        removeItem: (k: string) => store.delete(k),
      },
    })
    const afterSave = saveCustomRole('Audio FX', {
      role: 'audio',
      kind: 'agy',
      model: 'gemini-4-neon-medium',
      note: 'Generates SFX scripts',
      context: 'Keep audio assets under assets/sfx/',
    })
    expect(afterSave[0].id).toBe('custom:audio-fx')
    expect(allRolePresets().some((x) => x.id === 'custom:audio-fx')).toBe(true)

    const afterDel = deleteCustomRole('custom:audio-fx')
    expect(afterDel.some((x) => x.id === 'custom:audio-fx')).toBe(false)
  })
})
