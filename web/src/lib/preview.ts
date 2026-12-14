// Which viewer a file gets (DESIGN §16).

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

/** Above this a file is read from the device bit by bit. */
export const MAX_LOAD = 20 * 1024 * 1024

/** Drawing a waveform decodes the whole file; long ones would not fit in a
 *  phone's memory. */
export function drawsWave(name: string, size: number): boolean {
  return size <= (/\.(wav|flac)$/i.test(name) ? 80 : 30) * 1024 * 1024
}

export const isMarkdown = (name: string) => /\.(md|markdown)$/i.test(name)

export function clock(seconds: number): string {
  if (!Number.isFinite(seconds)) return '0:00'
  const s = Math.floor(seconds)
  const mm = String(Math.floor(s / 60) % 60)
  const h = Math.floor(s / 3600)
  return (h ? `${h}:${mm.padStart(2, '0')}` : mm) + ':' + String(s % 60).padStart(2, '0')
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
