import { describe, expect, it } from 'vitest'
import { exportFilename, transcriptToMarkdown } from './exportChat'
import type { Item } from './types'

describe('exportChat', () => {
  it('formats user turns, assistant replies, and folded tool actions into Markdown', () => {
    const items: Item[] = [
      { id: '1', kind: 'user', text: 'Fix the login bug' },
      { id: '2', kind: 'tool', tool: { name: 'Edit', kind: 'edit', title: 'src/auth.ts' } },
      { id: '3', kind: 'result', ref: '2', text: 'ok' },
      { id: '4', kind: 'text', text: 'Fixed the null check in `src/auth.ts`.' },
    ]
    const md = transcriptToMarkdown(items, {
      title: 'Auth bugfix',
      project: 'webapp',
      agentName: 'Claude Code',
      model: 'opus',
      exportedAt: new Date('2026-12-21T01:00:00Z'),
    })
    expect(md).toContain('# Auth bugfix')
    expect(md).toContain('Project: `webapp` · Agent: Claude Code (opus)')
    expect(md).toContain('## You\n\nFix the login bug')
    expect(md).toContain('<summary>Actions (1)</summary>')
    expect(md).toContain('## Claude Code\n\nFixed the null check in `src/auth.ts`.')
  })

  it('produces clean download filenames', () => {
    expect(exportFilename('Diseño & Auth v2!')).toBe('diseno-auth-v2.md')
    expect(exportFilename('   ', 'session')).toBe('session.md')
  })
})
