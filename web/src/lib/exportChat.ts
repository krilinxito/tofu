// Exports an agent's structured transcript to clean, readable Markdown.
import { blocks, stepTitle } from './conversation'
import type { Item } from './types'

export interface ExportMeta {
  title: string
  project: string
  agentName: string
  model?: string
  exportedAt?: Date
}

/** Formats raw transcript items into a clean Markdown document. */
export function transcriptToMarkdown(items: Item[], meta: ExportMeta): string {
  const bs = blocks(items)
  const when = (meta.exportedAt ?? new Date()).toISOString().slice(0, 16).replace('T', ' ') + ' UTC'
  const lines: string[] = [
    `# ${meta.title || meta.project}`,
    '',
    `> Project: \`${meta.project}\` · Agent: ${meta.agentName}${meta.model ? ` (${meta.model})` : ''} · Exported ${when}`,
    '',
  ]

  for (const b of bs) {
    if (b.type === 'user') {
      const txt = b.item.text?.trim()
      if (!txt && !b.item.images) continue
      lines.push('---', '', '## You', '')
      if (txt) lines.push(txt, '')
      else lines.push(`*(${b.item.images} attached image${b.item.images === 1 ? '' : 's'})*`, '')
    } else if (b.type === 'text') {
      const txt = b.item.text?.trim()
      if (!txt) continue
      lines.push(`## ${meta.agentName}`, '', txt, '')
    } else if (b.type === 'work') {
      const summary = b.steps.map((st) => stepTitle(st)).filter(Boolean)
      if (!summary.length) continue
      lines.push('<details>', `<summary>Actions (${summary.length})</summary>`, '')
      for (const s of summary) lines.push(`- ${s}`)
      lines.push('', '</details>', '')
    } else if (b.type === 'note') {
      const txt = b.item.text?.trim()
      if (txt) lines.push(`> *${txt}*`, '')
    }
  }

  return lines.join('\n').trimEnd() + '\n'
}

/** Safe filename slug for downloaded Markdown exports. */
export function exportFilename(title: string, fallback = 'chat'): string {
  const slug = title
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
  return `${slug || fallback}.md`
}

/** Triggers a browser/WebView file download for a Markdown string. */
export function downloadMarkdown(filename: string, content: string) {
  const blob = new Blob([content], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
