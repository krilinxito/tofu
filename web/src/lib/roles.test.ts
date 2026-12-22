import { describe, expect, it } from 'vitest'
import { BUILTIN_ROLES, allRolePresets, deleteCustomRole, saveCustomRole } from './roles'
import { teamProblem } from './team'

describe('roles', () => {
  it('provides valid built-in role presets', () => {
    expect(BUILTIN_ROLES.length).toBeGreaterThanOrEqual(5)
    for (const p of BUILTIN_ROLES) {
      expect(teamProblem([{ role: 'orchestrator', kind: 'claude' }, { ...p.member }])).toBe('')
    }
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
