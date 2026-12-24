import { describe, expect, it } from 'vitest'
import {
  formatTargetLabel,
  matchFallbackChain,
  nextFallbackTarget,
  normalizeFallback,
  starterPresets,
} from './fallback'
import type { FallbackSettings, Model, Team } from './types'

describe('fallback matching', () => {
  const cfg: FallbackSettings = {
    mode: 'both',
    on_quota: true,
    on_error: true,
    max_hops: 2,
    rules: [
      {
        from_kind: 'claude',
        from_model: 'opus',
        chain: [
          { kind: 'agy', model: 'gemini-carbon-high' },
          { kind: 'codex' },
        ],
      },
      {
        from_kind: 'claude',
        chain: [{ kind: 'agy', model: 'gemini-neon-high' }],
      },
    ],
  }

  it('prefers role-level fallback over global rules', () => {
    const team: Team = {
      members: [
        {
          role: 'architect',
          kind: 'claude',
          model: 'opus',
          fallback: [{ kind: 'codex', model: 'gpt-5-codex' }],
        },
      ],
    }
    const chain = matchFallbackChain({ kind: 'claude', model: 'opus', role: 'architect' }, team, cfg)
    expect(chain).toEqual([{ kind: 'codex', model: 'gpt-5-codex' }])
  })

  it('matches specific model substring before provider wildcard', () => {
    const opusChain = matchFallbackChain({ kind: 'claude', model: 'claude-opus-4-6' }, undefined, cfg)
    expect(opusChain[0]).toEqual({ kind: 'agy', model: 'gemini-carbon-high' })

    const sonnetChain = matchFallbackChain({ kind: 'claude', model: 'claude-sonnet-4-6' }, undefined, cfg)
    expect(sonnetChain[0]).toEqual({ kind: 'agy', model: 'gemini-neon-high' })
  })

  it('falls back to running.model when startup model is empty', () => {
    const chain = matchFallbackChain({ kind: 'claude', running: { model: 'claude-opus-4-6' } }, undefined, cfg)
    expect(chain[0]?.model).toBe('gemini-carbon-high')
  })

  it('skips uninstalled targets and self in nextFallbackTarget', () => {
    const next = nextFallbackTarget({ kind: 'claude', model: 'opus' }, undefined, cfg, ['claude', 'codex'])
    expect(next).toEqual({ kind: 'codex' })
  })

  it('formats concise human labels with optional model catalog lookup', () => {
    const models: Model[] = [{ id: 'gemini-carbon-high', name: 'Gemini Carbon (High)', base: 'Gemini Carbon', effort: 'high' }]
    expect(formatTargetLabel({ kind: 'agy', model: 'gemini-carbon-high' }, models)).toBe('Agy · Carbon (High)')
    expect(formatTargetLabel({ kind: 'claude', model: 'sonnet', effort: 'high' })).toBe('Claude · sonnet (high)')
    expect(formatTargetLabel({ kind: 'codex' })).toBe('Codex')
  })

  it('builds real model IDs for starter presets when agy models are loaded', () => {
    const agyModels: Model[] = [
      { id: 'gemini-carbon-medium', name: 'Gemini Carbon (Medium)', base: 'Gemini Carbon', effort: 'medium' },
      { id: 'gemini-carbon-high', name: 'Gemini Carbon (High)', base: 'Gemini Carbon', effort: 'high' },
      { id: 'gemini-neon-high', name: 'Gemini Neon (High)', base: 'Gemini Neon', effort: 'high' },
    ]
    const presets = starterPresets(['claude', 'agy'], { agy: agyModels })
    expect(presets[0].id).toBe('opus-to-carbon')
    expect(presets[0].rule.chain).toEqual([
      { kind: 'agy', model: 'gemini-carbon-high' },
      { kind: 'agy', model: 'gemini-neon-high' },
    ])
  })

  it('normalizes missing or out-of-range fallback settings safely', () => {
    const norm = normalizeFallback({ mode: 'both', on_quota: true, on_error: false, max_hops: 99, rules: [] })
    expect(norm.max_hops).toBe(4)
    expect(norm.on_error).toBe(false)
  })
})
