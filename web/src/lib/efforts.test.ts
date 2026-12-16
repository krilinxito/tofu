import { describe, expect, it } from 'vitest'
import { choiceOf, groupModels, idFor } from './efforts'

const agy = [
  { id: 'gemini-4-neon-high', name: 'Gemini 4 Neon (High)', base: 'Gemini 4 Neon', effort: 'high' },
  { id: 'gemini-4-neon-xhigh', name: 'Gemini 4 Neon (XHigh)', base: 'Gemini 4 Neon', effort: 'xhigh' },
  { id: 'gemini-4-neon-low', name: 'Gemini 4 Neon (Low)', base: 'Gemini 4 Neon', effort: 'low' },
  { id: 'gemini-pro-orchestrator-neon', name: 'Orchestrator (Neon)' },
  { id: 'claude-opus-5-5-medium', name: 'Claude Opus 5.5 (Medium)', base: 'Claude Opus 5.5', effort: 'medium' },
]

describe('model and effort pickers', () => {
  const cs = groupModels(agy)
  it('shows a model listed once per effort as one model with its efforts', () => {
    expect(cs.map((c) => c.name)).toEqual(['Gemini 4 Neon', 'Orchestrator (Neon)', 'Claude Opus 5.5'])
    expect(cs[0].efforts).toEqual(['low', 'high', 'xhigh'])
    expect(cs[1].efforts).toEqual([]) // takes --effort as it is
  })
  it('maps an effort to the right model id, and back', () => {
    expect(idFor(cs[0], 'xhigh')).toBe('gemini-4-neon-xhigh')
    expect(idFor(cs[0], 'max')).toBe('gemini-4-neon-high') // not there: high
    expect(idFor(cs[2])).toBe('claude-opus-5-5-medium') // no high: the middle one
    expect(idFor(cs[1], 'high')).toBe('gemini-pro-orchestrator-neon')
    expect(choiceOf(cs, 'gemini-4-neon-low')).toEqual({ choice: cs[0], fixed: 'low' })
    expect(choiceOf(cs, 'gemini-pro-orchestrator-neon')).toEqual({ choice: cs[1] })
    expect(choiceOf(cs, 'unknown')).toEqual({})
  })
  it('leaves Claude’s aliases alone', () => {
    expect(groupModels([{ id: 'opus', name: 'Opus' }])).toEqual([{ key: 'opus', name: 'Opus', ids: {}, efforts: [] }])
  })
})
