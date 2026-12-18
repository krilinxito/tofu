import { describe, expect, it } from 'vitest'
import { canReceive, commandOf, rows, sources, type Place } from './extensions'
import type { ExtItem } from './types'

const pc = (agent: string): Place => ({ dev: 'pc', devName: 'PC', agent })
const lap = (agent: string): Place => ({ dev: 'lap', devName: 'Laptop', agent })
const item = (agent: string, type: ExtItem['type'], name: string, hash: string, more: Partial<ExtItem> = {}): ExtItem => ({
  agent,
  type,
  name,
  hash,
  local: false,
  ...more,
})

describe('extensions matrix', () => {
  const places = [pc('claude'), pc('agy'), lap('claude')]
  const items = new Map([
    ['pc claude', [item('claude', 'skill', 'tidy', 'a'), item('claude', 'plugin', 'x@m', 'p'), item('claude', 'skill', 'w', '', { managed: 'synced' })]],
    ['pc agy', [item('agy', 'skill', 'tidy', 'b'), item('agy', 'mcp', 'db', 'm', { local: true })]],
    ['lap claude', [item('claude', 'skill', 'tidy', 'a')]],
  ])
  const rs = rows(places, items)

  it('lists one row per extension, skills first', () => {
    expect(rs.map((r) => `${r.type}/${r.name}`)).toEqual(['skill/tidy', 'skill/w', 'mcp/db', 'plugin/x@m'])
  })

  it('marks the odd copy out, the missing and the impossible', () => {
    expect(rs[0].cells.map((c) => c.state)).toEqual(['same', 'differs', 'same'])
    expect(rs[3].cells.map((c) => c.state)).toEqual(['same', 'n/a', 'missing'])
  })

  it('offers only copies that may travel', () => {
    expect(sources(rs[0]).map((c) => c.place.dev + c.place.agent)).toEqual(['pcclaude', 'lapclaude', 'pcagy'])
    const db = rs[2]
    expect(sources(db)).toEqual([]) // kept on the PC
    expect(canReceive(db, db.cells[0])).toBe(false)
    expect(canReceive(rs[1], rs[1].cells[2])).toBe(false) // synced by Claude itself
    expect(canReceive(rs[3], rs[3].cells[2])).toBe(true)
    expect(canReceive(rs[0], rs[0].cells[1])).toBe(true) // replace the odd one
  })

  it('shows the command without values', () => {
    const ex = { type: 'mcp' as const, server: { transport: 'stdio' as const, command: 'npx', args: ['-y', 'pkg'], env: ['API_KEY'] } }
    expect(commandOf('agy', 'mcp', 'db', ex)).toEqual(['agy mcp add --env API_KEY=… db -- npx -y pkg'])
    expect(commandOf('claude', 'mcp', 'db', ex)[0]).toContain('add-json --scope user db')
  })

  it('marks incompatible MCP servers as n/a with reasons', () => {
    const sse = item('claude', 'mcp', 'stream', 's1', {
      transport: 'sse',
      incompatible: { agy: 'agy does not support SSE MCP servers (only stdio and http)' },
    })
    const rs2 = rows([pc('claude'), pc('agy'), lap('claude')], new Map([['pc claude', [sse]]]))
    expect(rs2[0].transport).toBe('sse')
    expect(rs2[0].cells.map((c) => c.state)).toEqual(['same', 'n/a', 'missing'])
    expect(rs2[0].cells[1].reason).toContain('SSE')
    expect(canReceive(rs2[0], rs2[0].cells[1])).toBe(false)
    expect(canReceive(rs2[0], rs2[0].cells[2])).toBe(true)
    expect(commandOf('agy', 'mcp', 'stream', { type: 'mcp', server: { transport: 'sse', url: 'https://x/sse' } })).toEqual([])
  })
})
