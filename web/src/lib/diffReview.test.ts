import { describe, expect, it } from 'vitest'
import { commentLineOf, formatCommentLoc, formatDiffReview, parseUnifiedDiff, snippetForRange } from './diffReview'

const SAMPLE_DIFF = [
  'diff --git a/src/auth.ts b/src/auth.ts',
  'index 1111111..2222222 100644',
  '--- a/src/auth.ts',
  '+++ b/src/auth.ts',
  '@@ -10,4 +10,5 @@ export function login(user: string) {',
  '   const clean = user.trim()',
  '-  if (!clean) return false',
  '+  if (!clean) {',
  '+    return false',
  '+  }',
  '   return check(clean)',
  'diff --git a/docs/my notes.md b/docs/my notes.md',
  '--- a/docs/my notes.md',
  '+++ b/docs/my notes.md',
  '@@ -1,1 +1,2 @@',
  ' # Title',
  '+Added line',
  '\\ No newline at end of file',
].join('\n')

describe('diffReview', () => {
  it('parses file paths and accurate old/new line numbers across hunks', () => {
    const lines = parseUnifiedDiff(SAMPLE_DIFF)
    const authLines = lines.filter((l) => l.file === 'src/auth.ts' && l.side !== null)
    expect(authLines.map((l) => [l.kind, l.oldLine, l.newLine, l.code])).toEqual([
      ['ctx', 10, 10, '  const clean = user.trim()'],
      ['del', 11, null, '  if (!clean) return false'],
      ['add', null, 11, '  if (!clean) {'],
      ['add', null, 12, '    return false'],
      ['add', null, 13, '  }'],
      ['ctx', 12, 14, '  return check(clean)'],
    ])

    const notesAdd = lines.find((l) => l.file === 'docs/my notes.md' && l.kind === 'add')
    expect(notesAdd?.newLine).toBe(2)
    expect(commentLineOf(notesAdd!)).toEqual({ side: 'new', line: 2 })

    const noNewline = lines[lines.length - 1]
    expect(noNewline.kind).toBe('file-meta')
    expect(commentLineOf(noNewline)).toBeNull()
  })

  it('extracts multi-line snippets and formats compact review messages', () => {
    const lines = parseUnifiedDiff(SAMPLE_DIFF)
    const snippet = snippetForRange(lines, 'src/auth.ts', 'new', 11, 13)
    expect(snippet).toBe('  if (!clean) {\n    return false\n  }')

    expect(formatCommentLoc({ file: 'src/auth.ts', side: 'new', startLine: 11, endLine: 13 })).toBe('src/auth.ts:11-13')
    expect(formatCommentLoc({ file: 'src/auth.ts', side: 'old', startLine: 11, endLine: 11 })).toBe('src/auth.ts:old L11')

    const msg = formatDiffReview(
      [
        { id: '2', file: 'src/auth.ts', side: 'new', startLine: 11, endLine: 13, snippet, body: 'Log why login was rejected.' },
        { id: '1', file: 'docs/my notes.md', side: 'new', startLine: 2, endLine: 2, snippet: 'Added line', body: 'Fix wording.' },
      ],
      { branch: 'tofu/auth' },
    )
    expect(msg).toContain('Review comments on `tofu/auth`:')
    expect(msg.indexOf('docs/my notes.md:2')).toBeLessThan(msg.indexOf('src/auth.ts:11-13'))
    expect(msg).toContain('> `  if (!clean) {`')
    expect(msg).toContain('Log why login was rejected.')
    expect(msg).toContain('Please address these review comments.')
  })
})
