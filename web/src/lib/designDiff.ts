/**
 * Pure data structures, target URL/port parser, and token-frugal agent brief
 * generator for Tofu Design Canvas (ADR 0032).
 */

export interface ElementSource {
  framework: string
  file: string
  line: number | null
  component: string
}

export interface ElementBreadcrumb {
  label: string
  depth: number
}

export interface ElementComputed {
  display: string
  flexDirection: string
  justifyContent: string
  alignItems: string
  gap: string
  paddingTop: string
  paddingRight: string
  paddingBottom: string
  paddingLeft: string
  marginTop: string
  marginRight: string
  marginBottom: string
  marginLeft: string
  fontSize: string
  fontWeight: string
  lineHeight: string
  letterSpacing: string
  textAlign: string
  color: string
  backgroundColor: string
  backgroundAlpha: number
  borderRadius: string
  borderWidth: string
  borderColor: string
  opacity: string
  boxShadow: string
}

export interface ElementSnapshot {
  selector: string
  label: string
  tag: string
  classes: string[]
  text: string
  editableText: boolean
  rect: { x: number; y: number; width: number; height: number }
  source: ElementSource | null
  breadcrumb: ElementBreadcrumb[]
  patched: Record<string, string>
  origText?: string
  computed: ElementComputed
}

export interface StyleDiff {
  from: string
  to: string
}

export interface DesignChangeItem {
  selector: string
  label: string
  tag: string
  source: ElementSource | null
  styles: Record<string, StyleDiff>
  text?: { from: string; to: string }
  note: string
}

export type ParsedPreviewTarget =
  | { mode: 'port'; port: number; path: string; display: string }
  | { mode: 'project'; entry: string; display: string }

/** Converts a DOM style camelCase key (`fontSize`) to standard CSS (`font-size`). */
export function camelToKebab(prop: string): string {
  return prop.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase())
}

/** Parses user input like "5173", ":3000/app", "localhost:5173/login", or "site/index.html". */
export function parseTargetInput(raw: string): ParsedPreviewTarget | null {
  const s = raw.trim()
  if (!s) return null

  // Pure port or :port[/path]
  const portOnly = s.match(/^:?(\d{1,5})(\/.*)?$/)
  if (portOnly) {
    const port = Number(portOnly[1])
    if (port < 1 || port > 65535) return null
    const path = portOnly[2] || '/'
    if (path.startsWith('//')) return null
    return { mode: 'port', port, path, display: `localhost:${port}${path === '/' ? '' : path}` }
  }

  // localhost / 127.0.0.1 with or without http://
  const hostMatch = s.match(/^(?:https?:\/\/)?(?:localhost|127\.0\.0\.1):(\d{1,5})(\/[^\s]*)?$/i)
  if (hostMatch) {
    const port = Number(hostMatch[1])
    if (port < 1 || port > 65535) return null
    const path = hostMatch[2] || '/'
    if (path.startsWith('//')) return null
    return { mode: 'port', port, path, display: `localhost:${port}${path === '/' ? '' : path}` }
  }

  // Refuse arbitrary external URLs (Design Canvas only previews loopback or local project files)
  if (/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(s) || s.startsWith('//')) {
    return null
  }

  // Static HTML file inside the active project
  const entry = s.replace(/\\/g, '/').replace(/^\/+/, '')
  if (/\.html?$/i.test(entry) && !entry.includes('..')) {
    return { mode: 'project', entry, display: entry }
  }

  return null
}

/** Reports whether an element entry has at least one style patch, text edit, or note. */
export function hasMeaningfulChange(item: DesignChangeItem): boolean {
  const styleKeys = Object.keys(item.styles).filter((k) => {
    const d = item.styles[k]
    return d && d.from !== d.to
  })
  const textChanged = !!(item.text && item.text.from !== item.text.to)
  const hasNote = item.note.trim().length > 0
  return styleKeys.length > 0 || textChanged || hasNote
}

/** Shortens an absolute dev source path to a concise project-friendly path. */
export function shortSourceLabel(src: ElementSource | null): string {
  if (!src) return ''
  let file = (src.file || '').replace(/\\/g, '/')
  // Trim common absolute prefixes down to src/ or site/ or app/ or last 3 segments.
  const anchor = file.match(/(?:^|\/)((?:src|app|pages|components|lib|site|web|public)\/.+)$/i)
  if (anchor) {
    file = anchor[1]
  } else if (file.includes('/')) {
    const parts = file.split('/').filter(Boolean)
    if (parts.length > 3) file = parts.slice(-3).join('/')
  }
  if (file) {
    return src.line ? `${file}:${src.line}` : file
  }
  return src.component || ''
}

/** Formats queued visual edits & notes into a compact, token-saving agent prompt. */
export function formatDesignBrief(targetLabel: string, items: DesignChangeItem[], framework?: string): string {
  const active = items.filter(hasMeaningfulChange)
  if (!active.length) return ''

  const fw = framework && framework !== 'HTML' ? ` · ${framework}` : ''
  const lines: string[] = [`Apply these visual design edits from Tofu Design Canvas (\`${targetLabel}\`${fw}):`, '']

  active.forEach((item, idx) => {
    const srcHint = shortSourceLabel(item.source)
    const loc = srcHint ? ` (\`${srcHint}\`)` : ''
    lines.push(`${idx + 1}. \`${item.selector}\`${loc}`)

    if (item.text && item.text.from !== item.text.to) {
      lines.push(`   - Text: "${escapeQuote(item.text.from)}" → "${escapeQuote(item.text.to)}"`)
    }

    const cssDiffs = Object.entries(item.styles)
      .filter(([, d]) => d && d.from !== d.to)
      .map(([prop, d]) => `\`${camelToKebab(prop)}: ${d.from} → ${d.to}\``)
    if (cssDiffs.length) {
      lines.push(`   - CSS: ${cssDiffs.join(', ')}`)
    }

    const note = item.note.trim()
    if (note) {
      lines.push(`   - Note: ${note}`)
    }
    lines.push('')
  })

  lines.push('Keep edits scoped to the matching components/styles and preserve existing design tokens where appropriate.')
  return lines.join('\n')
}

function escapeQuote(s: string): string {
  return s.replace(/\s+/g, ' ').trim().replace(/"/g, '\\"')
}
