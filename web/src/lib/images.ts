export const MAX_IMAGE_BYTES = 15 * 1024 * 1024

export const ACCEPTED_IMAGES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

const EXT_RE = /\.(png|jpe?g|gif|webp)$/i

export function isSupportedImage(file: Pick<File, 'type' | 'name'>): boolean {
  if (file.type) return ACCEPTED_IMAGES.has(file.type.toLowerCase())
  return EXT_RE.test(file.name)
}

/** Pulls supported image files out of a paste or drop DataTransfer without duplicates. */
export function extractImages(dt: DataTransfer | null | undefined): File[] {
  if (!dt) return []
  const out: File[] = []
  const seen = new Set<string>()
  const add = (f: File | null) => {
    if (!f || !isSupportedImage(f)) return
    const key = `${f.name}:${f.size}:${f.type}:${f.lastModified}`
    if (seen.has(key)) return
    seen.add(key)
    out.push(f)
  }
  if (dt.items) {
    for (const item of Array.from(dt.items)) {
      if (item.kind === 'file') add(item.getAsFile())
    }
  }
  if (dt.files) {
    for (const file of Array.from(dt.files)) add(file)
  }
  return out
}

/** True when a clipboard paste carries images (and no plain text that should be pasted instead). */
export function shouldInterceptPaste(dt: DataTransfer | null | undefined): boolean {
  if (!dt) return false
  if (extractImages(dt).length === 0) return false
  return !(dt.getData('text/plain') ?? '').trim()
}

/** Combines uploaded image mentions (@.tofu/attachments/...) with optional message text. */
export function composeWithImages(text: string, mentions: string[]): string {
  const clean = text.trim()
  if (mentions.length === 0) return clean
  const prefix = mentions.join(' ')
  return clean ? `${prefix}\n${clean}` : prefix
}
