// Persisted Orchestra workspace layout: where the Team panel docks (top, left,
// right, or draggable/resizable floating window), independent graph visibility,
// and the position of the floating approvals/notifications card.

export type TeamDock = 'top' | 'left' | 'right' | 'float'
export type TeamView = 'lounge' | 'graph'

export interface FloatRect {
  x: number
  y: number
  w: number
  h: number
}

export interface Point {
  x: number
  y: number
}

interface StoredLayout {
  dock: TeamDock
  open: boolean
  showGraph: boolean
  view: TeamView
  floatRect: FloatRect
  alertsPos: Point | null
  alertsCollapsed: boolean
}

const KEY = 'tofu.teamLayout'
const VALID_DOCKS = new Set<TeamDock>(['top', 'left', 'right', 'float'])

export const DEFAULT_FLOAT: FloatRect = { x: 280, y: 72, w: 540, h: 340 }

export function clampPos(p: Point, w: number, h: number, vw: number, vh: number, pad = 12): Point {
  const maxX = Math.max(pad, vw - w - pad)
  const maxY = Math.max(pad, vh - h - pad)
  return {
    x: Math.round(Math.min(maxX, Math.max(pad, p.x))),
    y: Math.round(Math.min(maxY, Math.max(pad, p.y))),
  }
}

export function clampRect(r: FloatRect, vw: number, vh: number, minW = 300, minH = 200, pad = 12): FloatRect {
  const w = Math.round(Math.min(Math.max(minW, r.w), Math.max(minW, vw - pad * 2)))
  const h = Math.round(Math.min(Math.max(minH, r.h), Math.max(minH, vh - pad * 2)))
  const pos = clampPos({ x: r.x, y: r.y }, w, h, vw, vh, pad)
  return { x: pos.x, y: pos.y, w, h }
}

function load(): StoredLayout {
  const fallback: StoredLayout = {
    dock: 'top',
    open: true,
    showGraph: true,
    view: 'lounge',
    floatRect: { ...DEFAULT_FLOAT },
    alertsPos: null,
    alertsCollapsed: false,
  }
  if (typeof localStorage === 'undefined') return fallback
  try {
    const raw = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<StoredLayout>
    const dock = VALID_DOCKS.has(raw.dock as TeamDock) ? (raw.dock as TeamDock) : fallback.dock
    const open = typeof raw.open === 'boolean' ? raw.open : fallback.open
    const showGraph = typeof raw.showGraph === 'boolean' ? raw.showGraph : fallback.showGraph
    const view: TeamView = raw.view === 'graph' || raw.view === 'lounge' ? raw.view : fallback.view
    const fr = raw.floatRect
    const floatRect =
      fr && typeof fr.x === 'number' && typeof fr.y === 'number' && typeof fr.w === 'number' && typeof fr.h === 'number'
        ? { x: fr.x, y: fr.y, w: fr.w, h: fr.h }
        : fallback.floatRect
    const ap = raw.alertsPos
    const alertsPos = ap && typeof ap.x === 'number' && typeof ap.y === 'number' ? { x: ap.x, y: ap.y } : null
    const alertsCollapsed = typeof raw.alertsCollapsed === 'boolean' ? raw.alertsCollapsed : false
    return { dock, open, showGraph, view, floatRect, alertsPos, alertsCollapsed }
  } catch {
    return fallback
  }
}

class TeamLayout {
  #s = $state<StoredLayout>(load())

  #save() {
    if (typeof localStorage === 'undefined') return
    try {
      localStorage.setItem(KEY, JSON.stringify(this.#s))
    } catch {
      // ignore storage quota failures
    }
  }

  get dock(): TeamDock {
    return this.#s.dock
  }
  set dock(v: TeamDock) {
    this.#s.dock = v
    this.#s.open = true
    this.#save()
  }

  get open(): boolean {
    return this.#s.open
  }
  set open(v: boolean) {
    this.#s.open = v
    this.#save()
  }

  get showGraph(): boolean {
    return this.#s.showGraph
  }
  set showGraph(v: boolean) {
    this.#s.showGraph = v
    this.#save()
  }

  get view(): TeamView {
    return this.#s.view
  }
  set view(v: TeamView) {
    this.#s.view = v
    this.#s.showGraph = true
    this.#s.open = true
    this.#save()
  }

  get floatRect(): FloatRect {
    return this.#s.floatRect
  }
  setFloatRect(r: FloatRect) {
    this.#s.floatRect = r
    this.#save()
  }

  get alertsPos(): Point | null {
    return this.#s.alertsPos
  }
  setAlertsPos(p: Point | null) {
    this.#s.alertsPos = p
    this.#save()
  }

  get alertsCollapsed(): boolean {
    return this.#s.alertsCollapsed
  }
  set alertsCollapsed(v: boolean) {
    this.#s.alertsCollapsed = v
    this.#save()
  }
}

export const teamLayout = new TeamLayout()
