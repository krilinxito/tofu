// Unified diff parser with real old/new line numbers and inline review
// comment formatting (ADR 0055).

export type DiffLineKind = 'file-start' | 'file-meta' | 'hunk' | 'add' | 'del' | 'ctx'
export type CommentSide = 'old' | 'new'

export interface ParsedDiffLine {
  n: number
  kind: DiffLineKind
  text: string
  file: string
  oldLine: number | null
  newLine: number | null
  side: CommentSide | null
  code: string
}

export interface DiffComment {
  id: string
  file: string
  side: CommentSide
  startLine: number
  endLine: number
  snippet: string
  body: string
}

const HUNK_RE = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/

function unquoteGitPath(raw: string): string {
  const s = raw.trim()
  if (s.startsWith('"') && s.endsWith('"') && s.length >= 2) {
    return s
      .slice(1, -1)
      .replace(/\\"/g, '"')
      .replace(/\\\\/g, '\\')
      .replace(/\\t/g, '\t')
  }
  return s
}

function stripDiffPrefix(p: string): string {
  const clean = unquoteGitPath(p)
  if (clean === '/dev/null') return ''
  if (clean.startsWith('a/') || clean.startsWith('b/')) return clean.slice(2)
  return clean
}

function fileFromDiffHeader(line: string): string {
  // Handle both unquoted `diff --git a/foo b/bar` and quoted paths with spaces.
  const rest = line.slice('diff --git '.length)
  if (rest.startsWith('"')) {
    const closeA = rest.indexOf('" ', 1)
    if (closeA > 0) return stripDiffPrefix(rest.slice(closeA + 2))
  }
  const idx = rest.lastIndexOf(' b/')
  if (idx >= 0) return stripDiffPrefix(rest.slice(idx + 1))
  const parts = rest.split(' ')
  return parts.length >= 2 ? stripDiffPrefix(parts[parts.length - 1]) : ''
}

/** Parses unified git diff text into lines with per-file old and new line numbers. */
export function parseUnifiedDiff(raw: string): ParsedDiffLine[] {
  if (!raw) return []
  const rawLines = raw.split('\n')
  if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') rawLines.pop()

  const out: ParsedDiffLine[] = []
  let inHunk = false
  let file = ''
  let oldFile = ''
  let oldLine = 0
  let newLine = 0

  for (let i = 0; i < rawLines.length; i++) {
    const text = rawLines[i]
    if (text.startsWith('diff --git ')) {
      inHunk = false
      file = fileFromDiffHeader(text)
      oldFile = file
      out.push({ n: i + 1, kind: 'file-start', text, file, oldLine: null, newLine: null, side: null, code: '' })
      continue
    }
    if (!inHunk) {
      if (text.startsWith('--- ')) {
        const p = stripDiffPrefix(text.slice(4))
        if (p) oldFile = p
        out.push({ n: i + 1, kind: 'file-meta', text, file: file || oldFile, oldLine: null, newLine: null, side: null, code: '' })
        continue
      }
      if (text.startsWith('+++ ')) {
        const p = stripDiffPrefix(text.slice(4))
        if (p) file = p
        else if (oldFile) file = oldFile
        out.push({ n: i + 1, kind: 'file-meta', text, file, oldLine: null, newLine: null, side: null, code: '' })
        continue
      }
    }
    if (text.startsWith('@@')) {
      const m = HUNK_RE.exec(text)
      if (m) {
        inHunk = true
        oldLine = Number(m[1])
        newLine = Number(m[2])
      }
      out.push({ n: i + 1, kind: 'hunk', text, file, oldLine: null, newLine: null, side: null, code: '' })
      continue
    }
    if (!inHunk || text.startsWith('\\ No newline at end of file')) {
      out.push({ n: i + 1, kind: 'file-meta', text, file, oldLine: null, newLine: null, side: null, code: '' })
      continue
    }
    if (text.startsWith('+')) {
      const ln = newLine++
      out.push({ n: i + 1, kind: 'add', text, file, oldLine: null, newLine: ln, side: 'new', code: text.slice(1) })
    } else if (text.startsWith('-')) {
      const ln = oldLine++
      out.push({ n: i + 1, kind: 'del', text, file, oldLine: ln, newLine: null, side: 'old', code: text.slice(1) })
    } else {
      const o = oldLine++
      const nw = newLine++
      out.push({
        n: i + 1,
        kind: 'ctx',
        text,
        file,
        oldLine: o,
        newLine: nw,
        side: 'new',
        code: text.startsWith(' ') ? text.slice(1) : text,
      })
    }
  }
  return out
}

/** Line number used for commenting on a parsed diff line, or null if not commentable. */
export function commentLineOf(line: ParsedDiffLine): { side: CommentSide; line: number } | null {
  if (line.side === 'new' && line.newLine !== null) return { side: 'new', line: line.newLine }
  if (line.side === 'old' && line.oldLine !== null) return { side: 'old', line: line.oldLine }
  return null
}

/** Formats a file + line location like `src/app.ts:42` or `src/app.ts:old L12-15`. */
export function formatCommentLoc(c: Pick<DiffComment, 'file' | 'side' | 'startLine' | 'endLine'>): string {
  const start = Math.min(c.startLine, c.endLine)
  const end = Math.max(c.startLine, c.endLine)
  const span = start === end ? `${start}` : `${start}-${end}`
  return c.side === 'old' ? `${c.file}:old L${span}` : `${c.file}:${span}`
}

/** Builds a compact code snippet from selected diff lines (up to 4 lines). */
export function snippetForRange(
  lines: ParsedDiffLine[],
  file: string,
  side: CommentSide,
  startLine: number,
  endLine: number,
): string {
  const lo = Math.min(startLine, endLine)
  const hi = Math.max(startLine, endLine)
  const picked: string[] = []
  for (const l of lines) {
    if (l.file !== file || l.side !== side) continue
    const ln = side === 'old' ? l.oldLine : l.newLine
    if (ln !== null && ln >= lo && ln <= hi) {
      picked.push(l.code.length > 160 ? l.code.slice(0, 159) + '…' : l.code)
      if (picked.length >= 4) break
    }
  }
  return picked.join('\n')
}

/** Formats inline diff review comments into a concise message for an agent. */
export function formatDiffReview(
  comments: DiffComment[],
  scope?: { branch?: string; worktree?: string },
): string {
  if (!comments.length) return ''
  const sorted = [...comments].sort((a, b) => {
    if (a.file !== b.file) return a.file.localeCompare(b.file)
    if (a.startLine !== b.startLine) return a.startLine - b.startLine
    return a.endLine - b.endLine
  })
  const where = scope?.branch
    ? `\`${scope.branch}\``
    : scope?.worktree
      ? `worktree \`${scope.worktree}\``
      : 'the current diff'
  const blocks = sorted.map((c, idx) => {
    const head = `${idx + 1}. \`${formatCommentLoc(c)}\``
    const quote = c.snippet
      .split('\n')
      .filter((l) => l.trim() !== '')
      .slice(0, 4)
      .map((l) => `> \`${l}\``)
      .join('\n')
    const body = c.body.trim()
    return quote ? `${head}\n${quote}\n${body}` : `${head}\n${body}`
  })
  return `Review comments on ${where}:\n\n${blocks.join('\n\n')}\n\nPlease address these review comments.`
}
