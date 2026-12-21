// Project file @mention helpers for the chat composer.

export interface MentionSpan {
  start: number // index of '@'
  end: number // caret index
  query: string // text after '@'
}

/** Returns the active @query at the caret if the user is typing a file mention
 *  (after start-of-string or whitespace, with no whitespace inside the token). */
export function activeMention(text: string, cursor: number): MentionSpan | null {
  if (cursor <= 0 || cursor > text.length) return null
  let i = cursor - 1
  while (i >= 0 && !/\s/.test(text[i])) i--
  const start = i + 1
  if (text[start] !== '@') return null
  const query = text.slice(start + 1, cursor)
  if (query.includes('@')) return null
  return { start, end: cursor, query }
}

/** Replaces the active @query span with `@<path> ` and returns the new text and caret. */
export function insertMention(text: string, span: MentionSpan, path: string): { text: string; cursor: number } {
  const before = text.slice(0, span.start)
  const after = text.slice(span.end)
  const needsSpace = after.length === 0 || !/^\s/.test(after)
  const inserted = `@${path}${needsSpace ? ' ' : ''}`
  return { text: before + inserted + after, cursor: before.length + inserted.length }
}
