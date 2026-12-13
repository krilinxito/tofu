// Which viewer a file gets (DESIGN §16; read-only until Phase 6).

export type PreviewKind = 'image' | 'pdf' | 'audio' | 'video' | 'text' | 'large'

export const MAX_TEXT = 2 * 1024 * 1024

const EXT: Record<string, PreviewKind> = {}
for (const e of ['png', 'jpg', 'jpeg', 'gif', 'webp', 'avif', 'bmp', 'ico', 'svg']) EXT[e] = 'image'
for (const e of ['mp3', 'wav', 'ogg', 'oga', 'm4a', 'flac', 'aac', 'opus']) EXT[e] = 'audio'
for (const e of ['mp4', 'webm', 'mov', 'm4v', 'ogv']) EXT[e] = 'video'
EXT.pdf = 'pdf'

export function previewKind(name: string, size: number): PreviewKind {
  const ext = name.includes('.') ? name.split('.').pop()!.toLowerCase() : ''
  const k = EXT[ext]
  if (k) return k
  return size > MAX_TEXT ? 'large' : 'text'
}

/** True if the bytes look binary (a NUL in the first 8 KiB). */
export function looksBinary(b: Uint8Array): boolean {
  return b.subarray(0, 8192).includes(0)
}

export function humanSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}
