import { describe, expect, it } from 'vitest'
import { baseOf, indexChanges, parentOf, statusLetter } from './files'

describe('file change indexing', () => {
  it('propagates change marks to ancestor folders and groups deleted entries', () => {
    const idx = indexChanges([
      { path: 'src/lib/a.ts', status: 'added', kind: 'file' },
      { path: 'src/lib/b.ts', status: 'modified', kind: 'file' },
      { path: 'src/old.ts', status: 'deleted', kind: 'file' },
      { path: 'gone.txt', status: 'deleted', kind: 'file' },
    ])
    expect(idx.byPath.get('src/lib/a.ts')?.status).toBe('added')
    expect(idx.dirMarks.get('src/lib')).toBe('modified')
    expect(idx.dirMarks.get('src')).toBe('modified')
    expect(idx.deletedByDir.get('')?.map((x) => x.path)).toEqual(['gone.txt'])
    expect(idx.deletedByDir.get('src')?.map((x) => x.path)).toEqual(['src/old.ts'])
    expect(parentOf('src/lib/a.ts')).toBe('src/lib')
    expect(parentOf('gone.txt')).toBe('')
    expect(baseOf('src/lib/a.ts')).toBe('a.ts')
    expect(statusLetter.added).toBe('A')
  })
})
