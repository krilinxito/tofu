import { describe, expect, it } from 'vitest'
import { canClearForRewind, formatRestoreSummary, matchTurnCheckpoints } from './checkpoints'
import type { Block } from './conversation'
import type { Checkpoint } from './types'

const userBlock = (key: string, text: string, atMs: number): Block => ({
  type: 'user',
  key,
  item: { id: key, kind: 'user', text, at: atMs },
})

const cp = (id: string, prompt: string, createdAt: number, conv = 'c1', kind: Checkpoint['kind'] = 'turn'): Checkpoint => ({
  id,
  session: 's1',
  agent: 'a1',
  conversation: conv,
  tree_sha: 'a'.repeat(40),
  prompt,
  kind,
  created_at: createdAt,
})

describe('checkpoints', () => {
  it('matches turn checkpoints to their user messages without reusing checkpoints', () => {
    const list: Block[] = [
      userBlock('u1', 'Fix the header alignment', 1_700_000_010_000),
      userBlock('u2', 'Fix the header alignment', 1_700_000_120_000),
      userBlock('u3', 'Now run tests', 1_700_000_200_000),
    ]
    const cps: Checkpoint[] = [
      cp('cp3', 'Now run tests', 1_700_000_199, 'c1'),
      cp('cp-backup', 'Before rewind', 1_700_000_250, 'c1', 'backup'),
      cp('cp2', 'Fix the header alignment', 1_700_000_119, 'c1'),
      cp('cp1', 'Fix the header alignment', 1_700_000_009, ''),
      cp('cp-other', 'Now run tests', 1_700_000_199, 'c2'),
    ]
    const matched = matchTurnCheckpoints(list, cps, 'c1')
    expect(matched.get('u1')?.id).toBe('cp1')
    expect(matched.get('u2')?.id).toBe('cp2')
    expect(matched.get('u3')?.id).toBe('cp3')
    expect(matched.size).toBe(3)
  })

  it('formats restore summaries and clear eligibility accurately', () => {
    expect(formatRestoreSummary({ restored: ['a.ts', 'b.ts'], removed: ['c.ts'] })).toBe('Restored 2 files, removed 1 file')
    expect(formatRestoreSummary({ restored: [], removed: [] })).toBe('Files already match this checkpoint')
    expect(formatRestoreSummary({ restored: ['a.ts'], removed: [], cleared: true })).toBe('Restored 1 file and cleared context')

    expect(canClearForRewind({ kind: 'claude', state: 'idle' })).toBe(true)
    expect(canClearForRewind({ kind: 'codex', runtime: 'acp', state: 'idle' })).toBe(true)
    expect(canClearForRewind({ kind: 'claude', state: 'working' })).toBe(false)
    expect(canClearForRewind({ kind: 'shell', state: 'idle' })).toBe(false)
  })
})
