import { describe, expect, it } from 'vitest'
import { canClear, clearAsk, clearCommand } from './clear'

describe('clear context', () => {
  it('types each agent’s own command', () => {
    expect(clearCommand('claude')).toBe('/clear')
    expect(clearCommand('agy')).toBe('/clear')
    expect(clearCommand('shell')).toBeNull()
  })
  it('only for an agent that can take it', () => {
    expect(canClear({ kind: 'claude', state: 'idle' })).toBe(true)
    expect(canClear({ kind: 'agy', state: 'needs_input' })).toBe(false) // a dialog is open
    expect(canClear({ kind: 'agy', state: 'working' })).toBe(false) // it would wait in its queue
    expect(canClear({ kind: 'claude', state: 'idle', stopped: true })).toBe(false)
    expect(canClear({ kind: 'shell', state: 'idle' })).toBe(false)
  })
  it('says what is lost, subagents included', () => {
    const ask = clearAsk('Frontend', { subagents: [{ id: '1', type: 'x', description: '', state: 'working', started_at: 1 }] })
    expect(ask.title).toBe('Clear Frontend’s context?')
    expect(ask.body).toContain('1 running subagent end')
    expect(ask.body).toContain('can’t be undone')
    expect(ask.danger).toBe(true)
  })
})
