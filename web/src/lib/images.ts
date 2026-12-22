export const MAX_IMAGE_BYTES = 15 * 1024 * 1024
export const MAX_ATTACHMENT_BYTES = 25 * 1024 * 1024

export const ACCEPTED_IMAGES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

const EXT_RE = /\.(png|jpe?g|gif|webp)$/i

const DOC_EXT_RE =
  /\.(pdf|docx?|xlsx?|pptx?|odt|ods|odp|rtf|epub|txt|md|markdown|csv|tsv|json|jsonl|ya?ml|toml|xml|ini|conf|log|sql|graphql|tsx?|jsx?|mjs|cjs|py|go|rs|java|kt|[ch]|cpp|hpp|cs|rb|php|swift|luau?|svelte|vue|css|scss|diff|patch|proto)$/i

export const ACCEPT_ATTACHMENTS =
  'image/png,image/jpeg,image/gif,image/webp,.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.odt,.ods,.odp,.rtf,.epub,.txt,.md,.markdown,.csv,.tsv,.json,.jsonl,.yaml,.yml,.toml,.xml,.ini,.conf,.log,.sql,.graphql,.ts,.tsx,.js,.jsx,.py,.go,.rs,.java,.kt,.c,.h,.cpp,.hpp,.cs,.rb,.php,.swift,.lua,.luau,.svelte,.vue,.css,.scss,.diff,.patch,.proto'

export function isSupportedImage(file: Pick<File, 'type' | 'name'>): boolean {
  if (file.type) return ACCEPTED_IMAGES.has(file.type.toLowerCase())
  return EXT_RE.test(file.name)
}

export function isSupportedAttachment(file: Pick<File, 'type' | 'name'>): boolean {
  if (isSupportedImage(file)) return true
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
