import { describe, expect, it } from 'vitest'
import type { Daemon } from './api'
import { modelsLoading, modelsOf } from './models.svelte'
import modelsSrc from './models.svelte.ts?raw'

describe('modelsOf & modelsLoading', () => {
  it('loads models asynchronously and clears loading once settled', async () => {
    const fakeApi = {
      models: async (kind: string) => [{ id: `${kind}-1`, name: `${kind} One` }],
    } as unknown as Daemon

    expect(modelsLoading('http://test-models', 'claude')).toBe(true)
    expect(modelsOf(fakeApi, 'http://test-models', 'claude')).toEqual([])

    await new Promise((r) => setTimeout(r, 10))
    expect(modelsOf(fakeApi, 'http://test-models', 'claude')).toEqual([{ id: 'claude-1', name: 'claude One' }])
    expect(modelsLoading('http://test-models', 'claude')).toBe(false)
    expect(modelsLoading('http://test-models', 'shell')).toBe(false)
  })

  it('never writes reactive $state synchronously inside modelsOf (prevents Svelte 5 state_unsafe_mutation in $derived)', () => {
    const fnBody = /export function modelsOf[\s\S]*?return cache\[key\] \?\? \[\]/.exec(modelsSrc)?.[0] ?? ''
    const beforeThen = fnBody.split('.then(')[0] ?? ''
    expect(beforeThen).not.toMatch(/\b(cache|loaded|pending)\s*\[/)
  })
})
