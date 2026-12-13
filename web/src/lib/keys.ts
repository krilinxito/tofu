// Phone extra key row (DESIGN §13.2): byte sequences sent to the terminal.

export interface RowKey {
  label: string
  title: string
  seq?: string // omitted for the Ctrl modifier
}

export const ROW: RowKey[] = [
  { label: 'Esc', title: 'Escape', seq: '\x1b' },
  { label: 'Tab', title: 'Tab', seq: '\t' },
  { label: '⇧Tab', title: 'Shift+Tab', seq: '\x1b[Z' },
  { label: 'Ctrl', title: 'Ctrl: applies to the next key' },
  { label: '↑', title: 'Up', seq: '\x1b[A' },
  { label: '↓', title: 'Down', seq: '\x1b[B' },
  { label: '←', title: 'Left', seq: '\x1b[D' },
  { label: '→', title: 'Right', seq: '\x1b[C' },
  { label: '|', title: 'Pipe', seq: '|' },
  { label: '/', title: 'Slash', seq: '/' },
  { label: '~', title: 'Tilde', seq: '~' },
  { label: '⏎', title: 'Enter', seq: '\r' },
]

/** Ctrl+<key>: maps a single character to its control code (Ctrl+C = \x03). */
export function ctrlChar(d: string): string {
  if (d.length !== 1) return d
  const c = d.toUpperCase().charCodeAt(0)
  if (c >= 64 && c <= 95) return String.fromCharCode(c - 64)
  if (d === ' ') return '\x00'
  return d
}
