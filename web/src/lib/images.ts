export const MAX_IMAGE_BYTES = 15 * 1024 * 1024
export const MAX_ATTACHMENT_BYTES = 25 * 1024 * 1024

export const ACCEPTED_IMAGES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

export const ACCEPTED_AUDIO = new Set([
  'audio/mpeg',
  'audio/mp3',
  'audio/wav',
  'audio/x-wav',
  'audio/ogg',
  'audio/mp4',
  'audio/x-m4a',
  'audio/m4a',
  'audio/webm',
])

const EXT_RE = /\.(png|jpe?g|gif|webp)$/i

const AUDIO_EXT_RE = /\.(mp3|wav|ogg|m4a|webm)$/i

const DOC_EXT_RE =
  /\.(pdf|docx?|xlsx?|pptx?|odt|ods|odp|rtf|epub|txt|md|markdown|csv|tsv|json|jsonl|ya?ml|toml|xml|ini|conf|log|sql|graphql|tsx?|jsx?|mjs|cjs|py|go|rs|java|kt|[ch]|cpp|hpp|cs|rb|php|swift|luau?|svelte|vue|css|scss|diff|patch|proto)$/i

export const ACCEPT_ATTACHMENTS =
  'image/png,image/jpeg,image/gif,image/webp,audio/mpeg,audio/wav,audio/ogg,audio/mp4,audio/webm,.mp3,.wav,.ogg,.m4a,.webm,.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.odt,.ods,.odp,.rtf,.epub,.txt,.md,.markdown,.csv,.tsv,.json,.jsonl,.yaml,.yml,.toml,.xml,.ini,.conf,.log,.sql,.graphql,.ts,.tsx,.js,.jsx,.py,.go,.rs,.java,.kt,.c,.h,.cpp,.hpp,.cs,.rb,.php,.swift,.lua,.luau,.svelte,.vue,.css,.scss,.diff,.patch,.proto'

export function isSupportedImage(file: Pick<File, 'type' | 'name'>): boolean {
  if (file.type) return ACCEPTED_IMAGES.has(file.type.toLowerCase())
  return EXT_RE.test(file.name)
}

export function isSupportedAudio(file: Pick<File, 'type' | 'name'>): boolean {
  if (AUDIO_EXT_RE.test(file.name)) return true
  if (file.type) return ACCEPTED_AUDIO.has(file.type.toLowerCase())
  return false
}

export function isSupportedAttachment(file: Pick<File, 'type' | 'name'>): boolean {
  if (isSupportedImage(file) || isSupportedAudio(file)) return true
  return DOC_EXT_RE.test(file.name)
}

export function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

function extractMatching(dt: DataTransfer | null | undefined, pred: (f: File) => boolean): File[] {
  if (!dt) return []
  const out: File[] = []
  const seen = new Set<string>()
  const add = (f: File | null) => {
    if (!f || !pred(f)) return
    // Chromium/WebView2 stamps a fresh lastModified on clipboard synthetic files,
    // so deduplicate without lastModified to avoid duplicating pasted images.
    const key = `${f.name}:${f.size}:${f.type}`
    if (seen.has(key)) return
    seen.add(key)
    out.push(f)
  }
  // Prefer dt.items when it exposes file entries; dt.files mirrors the exact same
  // clipboard payload with potentially different File instances / timestamps.
  let hasFileItems = false
  if (dt.items && dt.items.length > 0) {
    for (const item of Array.from(dt.items)) {
      if (item.kind === 'file') {
        hasFileItems = true
        add(item.getAsFile())
      }
    }
  }
  if (!hasFileItems && dt.files) {
    for (const file of Array.from(dt.files)) add(file)
  }
  return out
}

/** Pulls supported image files out of a paste or drop DataTransfer without duplicates. */
export function extractImages(dt: DataTransfer | null | undefined): File[] {
  return extractMatching(dt, isSupportedImage)
}

/** Pulls supported images and documents out of a paste or drop DataTransfer without duplicates. */
export function extractAttachments(dt: DataTransfer | null | undefined): File[] {
  return extractMatching(dt, isSupportedAttachment)
}

/** True when a clipboard paste carries images (and no plain text that should be pasted instead). */
export function shouldInterceptPaste(dt: DataTransfer | null | undefined): boolean {
  if (!dt) return false
  if (extractImages(dt).length === 0) return false
  return !(dt.getData('text/plain') ?? '').trim()
}

/** True when a clipboard paste carries supported files/images (and no plain text). */
export function shouldInterceptAttachmentPaste(dt: DataTransfer | null | undefined): boolean {
  if (!dt) return false
  if (extractAttachments(dt).length === 0) return false
  return !(dt.getData('text/plain') ?? '').trim()
}

/** Combines uploaded attachment mentions (@.tofu/attachments/...) with optional message text. */
export function composeWithImages(text: string, mentions: string[]): string {
  const clean = text.trim()
  if (mentions.length === 0) return clean
  const prefix = mentions.join(' ')
  return clean ? `${prefix}\n${clean}` : prefix
}

export interface AttachmentMention {
  path: string
  name: string
  label: string
  kind: 'image' | 'audio' | 'file'
}

const ATTACH_MENTION_RE = /(^|[\s([\]])@(\.tofu\/attachments\/[A-Za-z0-9._-]+)/g

function friendlyAttachmentLabel(name: string): string {
  const dot = name.lastIndexOf('.')
  if (dot <= 0) return name
  const ext = name.slice(dot)
  const stem = name.slice(0, dot)
  // SaveImage writes `img-<16 chars>.<ext>`; SaveAttachment writes `<stem>-<8 chars>.<ext>`.
  const m = stem.match(/^(.+)-[a-z0-9]{8,16}$/i)
  if (!m) return name
  const base = m[1]
  return base === 'img' ? `image${ext}` : `${base}${ext}`
}

/**
 * Strips `@.tofu/attachments/<filename>` tokens from displayed user text while
 * leaving regular repository `@src/...` and `@agent` mentions untouched.
 */
export function stripAttachmentMentions(text: string): {
  text: string
  attachments: AttachmentMention[]
} {
  if (!text.includes('@.tofu/attachments/')) {
    return { text, attachments: [] }
  }
  const attachments: AttachmentMention[] = []
  const seen = new Set<string>()

  const stripped = text.replace(ATTACH_MENTION_RE, (full, lead: string, path: string) => {
    const name = path.slice('.tofu/attachments/'.length)
    if (!name || name === '.' || name === '..' || name.includes('..')) {
      return full
    }
    if (!seen.has(path)) {
      seen.add(path)
      const kind: AttachmentMention['kind'] = EXT_RE.test(name)
        ? 'image'
        : AUDIO_EXT_RE.test(name)
          ? 'audio'
          : 'file'
      attachments.push({ path, name, label: friendlyAttachmentLabel(name), kind })
    }
    return lead
  })

  if (attachments.length === 0) {
    return { text, attachments }
  }

  // Collapse lines that contained only attachment mentions, while preserving user newlines.
  const lines = stripped.split('\n').map((line) => line.replace(/[ \t]{2,}/g, ' ').trimEnd())
  while (lines.length > 0 && lines[0].trim() === '') lines.shift()
  while (lines.length > 0 && lines[lines.length - 1].trim() === '') lines.pop()
  return { text: lines.join('\n').trim(), attachments }
}
