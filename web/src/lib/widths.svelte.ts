// Widths of the side panels the user dragged (Resizer.svelte), remembered on
// this device. A panel without one keeps the width its CSS gives it.
const KEY = 'tofu.widths'

function load(): Record<string, number> {
  try {
    const o = JSON.parse(localStorage.getItem(KEY) ?? '{}')
    return Object.fromEntries(Object.entries(o).filter(([, v]) => typeof v === 'number' && v > 0)) as Record<string, number>
  } catch {
    return {}
  }
}

class Widths {
  #w = $state<Record<string, number>>(load())

  /** The width to put in a style, or undefined to keep the CSS one. */
  css(name: string): string | undefined {
    const w = this.#w[name]
    return w ? `${w}px` : undefined
  }

  set(name: string, px: number | null) {
    if (px === null) delete this.#w[name]
    else this.#w[name] = Math.round(px)
    localStorage.setItem(KEY, JSON.stringify(this.#w))
  }
}

export const widths = new Widths()

/** Keeps a width between its limits. */
export function clamp(px: number, min: number, max: number) {
  return Math.min(max, Math.max(min, px))
}
