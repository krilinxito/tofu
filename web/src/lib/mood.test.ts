import { describe, expect, it } from 'vitest'
import { homeMood, type MoodInput } from './mood'
import type { AgentState } from './types'

const dev = (online: boolean | null, name = 'pc') => ({ name, online })
const agent = (kind: string, state: AgentState, attention = false, background?: string[]) => ({ kind, state, attention, background })
const sess = (id: string, ...agents: ReturnType<typeof agent>[]) => ({ device: 'https://pc', id, agents })
const mood = (s: MoodInput) => homeMood(s)

describe('homeMood', () => {
  it('handles devices', () => {
    expect(mood({ devices: [], live: [] }).mood).toBe('wink')
    expect(mood({ devices: [dev(null)], live: [] }).mood).toBe('stretch')
    expect(mood({ devices: [dev(false, 'pc'), dev(false, 'laptop')], live: [] })).toEqual({ mood: 'grumpy', line: 'Can’t reach pc, laptop' })
    expect(mood({ devices: [dev(false), dev(true)], live: [] }).mood).toBe('sleepy')
  })

  it('puts the most urgent first', () => {
    const live = [sess('a', agent('claude', 'working')), sess('b', agent('agy', 'error')), sess('c', agent('claude', 'needs_input'))]
    expect(mood({ devices: [dev(true)], live })).toEqual({
      mood: 'surprised',
      line: 'Claude Code needs you',
      open: { device: 'https://pc', id: 'c' },
    })
    expect(mood({ devices: [dev(true)], live: live.slice(0, 2) })).toEqual({
      mood: 'grumpy',
      line: 'Antigravity hit an error',
      open: { device: 'https://pc', id: 'b' },
    })
    expect(mood({ devices: [dev(true)], live: live.slice(0, 1) })).toEqual({ mood: 'walking', line: '1 agent working' })
  })

  it('tells finished from needing you', () => {
    const live = [sess('a', agent('claude', 'working')), sess('b', agent('agy', 'idle', true))]
    expect(mood({ devices: [dev(true)], live })).toEqual({
      mood: 'walking',
      line: 'Antigravity finished · 1 working',
      open: { device: 'https://pc', id: 'b' },
    })
    expect(mood({ devices: [dev(true)], live: live.slice(1) })).toMatchObject({ mood: 'happy', line: 'Antigravity finished' })
  })

  it('rests only when nobody is at anything', () => {
    const cmd = { ...agent('claude', 'working'), waiting_cmd: 'npm test' }
    expect(mood({ devices: [dev(true)], live: [sess('a', cmd), sess('b', cmd)] })).toEqual({ mood: 'walking', line: '2 agents working' })
    expect(mood({ devices: [dev(true)], live: [sess('a', agent('claude', 'idle', true, ['npm test']))] })).toEqual({
      mood: 'thinking',
      line: 'Running in the background',
    })
  })

  it('counts and rests', () => {
    const two = [sess('a', agent('claude', 'needs_input'), agent('agy', 'needs_input'))]
    expect(mood({ devices: [dev(true)], live: two }).line).toBe('2 agents need you')
    expect(mood({ devices: [dev(true)], live: [sess('a', agent('claude', 'auth_required'))] }).line).toBe('Claude Code needs you to sign in')
    expect(mood({ devices: [dev(true)], live: [sess('a', agent('shell', 'starting'))] })).toEqual({ mood: 'loaf', line: '1 session, idle' })
    expect(mood({ devices: [dev(true)], live: [sess('a', agent('claude', 'ended')), sess('b', agent('agy', 'idle'))] })).toEqual({
      mood: 'loaf',
      line: '2 sessions, all idle',
    })
    expect(mood({ devices: [dev(true)], live: [], viewing: true })).toEqual({ mood: 'reading', line: 'Viewing history' })
    expect(mood({ devices: [dev(true)], live: [] })).toEqual({ mood: 'sleepy', line: 'Nothing running' })
  })
})
