import type { FileChange, FileChangeStatus } from './types'

export interface ChangeIndex {
  byPath: Map<string, FileChange>
  /** Folders that have changed descendants (excluding their own direct status). */
  dirMarks: Map<string, FileChangeStatus>
  /** Deleted entries grouped by their parent folder ('' = project root). */
  deletedByDir: Map<string, FileChange[]>
}

const RANK: Record<FileChangeStatus, number> = {
  modified: 4,
  added: 3,
  renamed: 2,
  deleted: 1,
}

export const statusLetter: Record<FileChangeStatus, string> = {
  added: 'A',
  modified: 'M',
  deleted: 'D',
  renamed: 'R',
}

export const statusLabel: Record<FileChangeStatus, string> = {
  added: 'Added',
  modified: 'Modified',
  deleted: 'Deleted',
  renamed: 'Renamed',
}

export function parentOf(path: string): string {
  const i = path.lastIndexOf('/')
  return i < 0 ? '' : path.slice(0, i)
}

export function baseOf(path: string): string {
  const i = path.lastIndexOf('/')
  return i < 0 ? path : path.slice(i + 1)
}

/** Builds fast lookups so the file tree can badge changed files, dot parent
 *  folders and show deleted items in place. */
export function indexChanges(changes: FileChange[]): ChangeIndex {
  const byPath = new Map<string, FileChange>()
  const dirMarks = new Map<string, FileChangeStatus>()
  const deletedByDir = new Map<string, FileChange[]>()

  for (const c of changes) {
    byPath.set(c.path, c)
    if (c.status === 'deleted') {
      const parent = parentOf(c.path)
      // If a whole folder was deleted, skip listing its nested deleted children
      // separately inside nonexistent parent folders.
      const list = deletedByDir.get(parent) ?? []
      list.push(c)
      deletedByDir.set(parent, list)
    }
    const parts = c.path.split('/')
    for (let i = 1; i < parts.length; i++) {
      const ancestor = parts.slice(0, i).join('/')
      const prev = dirMarks.get(ancestor)
      if (!prev || RANK[c.status] > RANK[prev]) dirMarks.set(ancestor, c.status)
    }
  }
  return { byPath, dirMarks, deletedByDir }
}
